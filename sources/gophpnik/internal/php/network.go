package php

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const networkBufferLimit = 64 << 20

// Network handles retain identity across goroutines. A registry is owned by a
// CLI run, REPL session, or HTTP server. Close handles explicitly in requests.
type networkResource struct {
	kind                      string
	value                     any
	closer                    io.Closer
	owner                     *runtimeResources
	closed                    atomic.Bool
	once                      sync.Once
	reader, writer, operation sync.Mutex
}

func (r *networkResource) Close() error {
	var err error
	r.once.Do(func() {
		r.closed.Store(true)
		err = r.closer.Close()
		r.owner.mu.Lock()
		delete(r.owner.network, r)
		r.owner.mu.Unlock()
	})
	return err
}
func (vm *VM) networkHandle(kind string, value any, closer io.Closer) (Value, error) {
	owner := vm.sharedTasks.resources
	owner.mu.Lock()
	if owner.closed || len(owner.network) >= 128 {
		owner.mu.Unlock()
		closer.Close()
		return Value{}, fmt.Errorf("network handle registry closed or limit reached (128)")
	}
	r := &networkResource{kind: kind, value: value, closer: closer, owner: owner}
	owner.network[r] = struct{}{}
	owner.mu.Unlock()
	return Value{Kind: "network", network: r}, nil
}
func requireNetwork(v Value, kind string) (*networkResource, error) {
	if v.Kind != "network" || v.network == nil {
		return nil, fmt.Errorf("expected %s handle", kind)
	}
	r := v.network
	if r.kind != kind {
		return nil, fmt.Errorf("expected %s handle, got %s", kind, r.kind)
	}
	if r.closed.Load() {
		return nil, fmt.Errorf("%s handle is closed", kind)
	}
	return r, nil
}

type networkOptions map[string]Value

func readNetworkOptions(args []Value, index int, allowed ...string) (networkOptions, error) {
	opts := networkOptions{}
	if len(args) <= index {
		return opts, nil
	}
	v := args[index]
	if v.Kind != "array" || v.A == nil {
		return nil, fmt.Errorf("options must be an associative array")
	}
	names := map[string]bool{}
	for _, name := range allowed {
		names[name] = true
	}
	for _, e := range v.A.Entries {
		if e.Key.Kind != "string" || !names[e.Key.S] {
			return nil, fmt.Errorf("unknown option %q", e.Key.Text())
		}
		opts[e.Key.S] = e.Value
	}
	return opts, nil
}
func (o networkOptions) text(key, def string) (string, error) {
	v, ok := o[key]
	if !ok {
		return def, nil
	}
	if v.Kind != "string" {
		return "", fmt.Errorf("%s must be a string", key)
	}
	return v.S, nil
}
func (o networkOptions) number(key string, def, min, max int64) (int64, error) {
	v, ok := o[key]
	if !ok {
		return def, nil
	}
	if v.Kind != "int" || v.I < min || v.I > max {
		return 0, fmt.Errorf("%s must be an integer between %d and %d", key, min, max)
	}
	return v.I, nil
}
func (o networkOptions) boolean(key string, def bool) (bool, error) {
	v, ok := o[key]
	if !ok {
		return def, nil
	}
	if v.Kind != "bool" {
		return false, fmt.Errorf("%s must be a bool", key)
	}
	return v.Truth(), nil
}
func (o networkOptions) context(parent context.Context, def int64) (context.Context, context.CancelFunc, error) {
	ms, err := o.number("timeout_ms", def, -1, 86400000)
	if err != nil {
		return nil, nil, err
	}
	if ms == 0 {
		return nil, nil, fmt.Errorf("timeout_ms must be positive or -1 (unlimited)")
	}
	return operationContext(parent, []Value{Int(ms)}, 0, def)
}
func networkContext(parent context.Context, args []Value, index int, def int64) (context.Context, context.CancelFunc, error) {
	if len(args) > index && args[index].Kind == "int" && args[index].I == 0 {
		return nil, nil, fmt.Errorf("timeout_ms must be positive or -1")
	}
	return operationContext(parent, args, index, def)
}

// Cancellation interrupts blocked network operations. A timeout invalidates the
// handle rather than leaving half-read protocol state available to another VM.
func closeOnCancel(ctx context.Context, closer io.Closer) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); _ = closer.Close() })
	return func() {
		if !stop() {
			<-done
		}
	}
}
func contextError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
func requireText(v Value, label string) (string, error) {
	if v.Kind != "string" {
		return "", fmt.Errorf("%s must be a string", label)
	}
	return v.S, nil
}
func (vm *VM) networkPath(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return vm.filePath(path), nil
}
func (vm *VM) tlsOptions(opts networkOptions, server bool) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	var err error
	config.ServerName, err = opts.text("server_name", "")
	if err != nil {
		return nil, err
	}
	ca, err := opts.text("ca_file", "")
	if err != nil {
		return nil, err
	}
	if ca != "" {
		path, e := vm.networkPath(ca)
		if e != nil {
			return nil, e
		}
		pem, e := os.ReadFile(path)
		if e != nil {
			return nil, e
		}
		pool, e := x509.SystemCertPool()
		if e != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("ca_file contains no certificates")
		}
		config.RootCAs = pool
	}
	cert, err := opts.text("cert_file", "")
	if err != nil {
		return nil, err
	}
	key, err := opts.text("key_file", "")
	if err != nil {
		return nil, err
	}
	if server || cert != "" || key != "" {
		if cert == "" || key == "" {
			return nil, fmt.Errorf("cert_file and key_file are required together")
		}
		cp, e := vm.networkPath(cert)
		if e != nil {
			return nil, e
		}
		kp, e := vm.networkPath(key)
		if e != nil {
			return nil, e
		}
		pair, e := tls.LoadX509KeyPair(cp, kp)
		if e != nil {
			return nil, e
		}
		config.Certificates = []tls.Certificate{pair}
	}
	return config, nil
}
func setConnDeadline(ctx context.Context, set func(time.Time) error) error {
	deadline, _ := ctx.Deadline()
	return set(deadline)
}
