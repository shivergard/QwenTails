package php

import (
	"bytes"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type sshConnection struct{ client *ssh.Client }

func (s *sshConnection) Close() error { return s.client.Close() }

type limitedNetworkOutput struct {
	data     bytes.Buffer
	limit    int
	overflow bool
	abort    func()
}

func (w *limitedNetworkOutput) Write(p []byte) (int, error) {
	if len(p) > w.limit-w.data.Len() {
		w.overflow = true
		w.abort()
		return 0, fmt.Errorf("command output exceeds max_bytes")
	}
	return w.data.Write(p)
}
func (vm *VM) sshBuiltin(name string, args []Value) (Value, error) {
	if name == "ssh_connect" {
		address, err := requireText(args[0], "address")
		if err != nil {
			return Value{}, err
		}
		if _, _, err = net.SplitHostPort(address); err != nil {
			return Value{}, fmt.Errorf("SSH address must include a port: %w", err)
		}
		user, err := requireText(args[1], "username")
		if err != nil || user == "" {
			return Value{}, fmt.Errorf("username must be a nonempty string")
		}
		opts, err := readNetworkOptions(args, 2, "password", "private_key", "private_key_file", "passphrase", "known_hosts", "host_key_sha256", "timeout_ms")
		if err != nil {
			return Value{}, err
		}
		config := &ssh.ClientConfig{User: user}
		if _, ok := opts["password"]; ok {
			password, e := opts.text("password", "")
			if e != nil {
				return Value{}, e
			}
			config.Auth = append(config.Auth, ssh.Password(password))
		}
		pem, err := opts.text("private_key", "")
		if err != nil {
			return Value{}, err
		}
		keyPath, err := opts.text("private_key_file", "")
		if err != nil {
			return Value{}, err
		}
		if pem != "" && keyPath != "" {
			return Value{}, fmt.Errorf("choose private_key or private_key_file")
		}
		if keyPath != "" {
			path, e := vm.networkPath(keyPath)
			if e != nil {
				return Value{}, e
			}
			data, e := os.ReadFile(path)
			if e != nil {
				return Value{}, e
			}
			pem = string(data)
		}
		if pem != "" {
			passphrase, e := opts.text("passphrase", "")
			if e != nil {
				return Value{}, e
			}
			var signer ssh.Signer
			if passphrase != "" {
				signer, e = ssh.ParsePrivateKeyWithPassphrase([]byte(pem), []byte(passphrase))
			} else {
				signer, e = ssh.ParsePrivateKey([]byte(pem))
			}
			if e != nil {
				return Value{}, e
			}
			config.Auth = append(config.Auth, ssh.PublicKeys(signer))
		}
		if len(config.Auth) == 0 {
			return Value{}, fmt.Errorf("password or private key authentication is required")
		}
		fingerprint, err := opts.text("host_key_sha256", "")
		if err != nil {
			return Value{}, err
		}
		hosts, err := opts.text("known_hosts", "")
		if err != nil {
			return Value{}, err
		}
		if fingerprint != "" && hosts != "" {
			return Value{}, fmt.Errorf("choose known_hosts or host_key_sha256")
		}
		if fingerprint != "" {
			if !strings.HasPrefix(fingerprint, "SHA256:") {
				return Value{}, fmt.Errorf("host_key_sha256 must be an OpenSSH SHA256 fingerprint")
			}
			config.HostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
				if subtle.ConstantTimeCompare([]byte(fingerprint), []byte(ssh.FingerprintSHA256(key))) != 1 {
					return fmt.Errorf("SSH host key fingerprint mismatch")
				}
				return nil
			}
		} else {
			if hosts == "" {
				home, e := os.UserHomeDir()
				if e != nil {
					return Value{}, e
				}
				hosts = filepath.Join(home, ".ssh", "known_hosts")
			}
			hosts, err = vm.networkPath(hosts)
			if err != nil {
				return Value{}, err
			}
			config.HostKeyCallback, err = knownhosts.New(hosts)
			if err != nil {
				return Value{}, fmt.Errorf("load known_hosts: %w", err)
			}
		}
		ctx, cancel, err := opts.context(vm.ctx, 10000)
		if err != nil {
			return Value{}, err
		}
		defer cancel()
		raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
		if err != nil {
			return Value{}, err
		}
		stop := closeOnCancel(ctx, raw)
		_ = setConnDeadline(ctx, raw.SetDeadline)
		conn, channels, requests, err := ssh.NewClientConn(raw, address, config)
		stop()
		if err != nil {
			raw.Close()
			return Value{}, contextError(ctx, err)
		}
		if ctx.Err() != nil {
			conn.Close()
			return Value{}, ctx.Err()
		}
		_ = raw.SetDeadline(time.Time{})
		client := &sshConnection{client: ssh.NewClient(conn, channels, requests)}
		return vm.networkHandle("SSH", client, client)
	}
	if name == "ssh_close" {
		if args[0].Kind != "network" || args[0].network == nil || args[0].network.kind != "SSH" {
			return Value{}, fmt.Errorf("expected SSH handle")
		}
		return Value{}, args[0].network.Close()
	}
	r, err := requireNetwork(args[0], "SSH")
	if err != nil {
		return Value{}, err
	}
	command, err := requireText(args[1], "command")
	if err != nil {
		return Value{}, err
	}
	opts, err := readNetworkOptions(args, 2, "stdin", "env", "timeout_ms", "max_bytes")
	if err != nil {
		return Value{}, err
	}
	stdin, err := opts.text("stdin", "")
	if err != nil {
		return Value{}, err
	}
	limit, err := opts.number("max_bytes", 8<<20, 1, networkBufferLimit)
	if err != nil {
		return Value{}, err
	}
	environment := map[string]string{}
	if e, ok := opts["env"]; ok {
		if e.Kind != "array" || e.A == nil {
			return Value{}, fmt.Errorf("env must be an associative array")
		}
		for _, entry := range e.A.Entries {
			if entry.Key.Kind != "string" || entry.Value.Kind != "string" {
				return Value{}, fmt.Errorf("env requires string names and values")
			}
			environment[entry.Key.S] = entry.Value.S
		}
	}
	ctx, cancel, err := opts.context(vm.ctx, 30000)
	if err != nil {
		return Value{}, err
	}
	defer cancel()
	stop := closeOnCancel(ctx, r)
	defer stop()
	r.operation.Lock()
	defer r.operation.Unlock()
	if r.closed.Load() {
		return Value{}, fmt.Errorf("SSH handle is closed")
	}
	session, err := r.value.(*sshConnection).client.NewSession()
	if err != nil {
		return Value{}, contextError(ctx, err)
	}
	defer session.Close()
	for key, value := range environment {
		if err = session.Setenv(key, value); err != nil {
			return Value{}, err
		}
	}
	stdout := &limitedNetworkOutput{limit: int(limit), abort: func() { _ = r.Close() }}
	stderr := &limitedNetworkOutput{limit: int(limit), abort: func() { _ = r.Close() }}
	session.Stdout, session.Stderr, session.Stdin = stdout, stderr, strings.NewReader(stdin)
	err = session.Run(command)
	// Run waits for the stream-copy goroutines before these buffers are read.
	if ctx.Err() != nil {
		return Value{}, ctx.Err()
	}
	if stdout.overflow || stderr.overflow {
		return Value{}, fmt.Errorf("SSH output exceeds max_bytes")
	}
	status := 0
	if err != nil {
		var exit *ssh.ExitError
		if !errors.As(err, &exit) {
			return Value{}, err
		}
		status = exit.ExitStatus()
	}
	return commandResponse(stdout.data.String(), stderr.data.String(), status), nil
}

var _ io.Closer = (*sshConnection)(nil)
