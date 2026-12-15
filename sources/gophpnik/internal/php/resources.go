package php

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Resource handles retain identity across VM snapshots. Their owner is the
// shared registry, which is scoped to a server, a CLI run, or a REPL session.
type runtimeResources struct {
	mu            sync.Mutex
	closed        bool
	network       map[*networkResource]struct{}
	channels      map[*goChannel]struct{}
	namedChannels map[string]*goChannel
	databases     map[string]*boltDB
	sockets       map[*webSocket]struct{}
}

func newResources() *runtimeResources {
	return &runtimeResources{network: make(map[*networkResource]struct{}), channels: make(map[*goChannel]struct{}), namedChannels: make(map[string]*goChannel), databases: make(map[string]*boltDB), sockets: make(map[*webSocket]struct{})}
}

func (r *runtimeResources) close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	channels := make([]*goChannel, 0, len(r.channels))
	for c := range r.channels {
		channels = append(channels, c)
	}
	sockets := make([]*webSocket, 0, len(r.sockets))
	for s := range r.sockets {
		sockets = append(sockets, s)
	}
	databases := make([]*boltDB, 0, len(r.databases))
	for d := range r.databases {
		databases = append(databases, r.databases[d])
	}
	network := make([]*networkResource, 0, len(r.network))
	for n := range r.network {
		network = append(network, n)
	}
	r.mu.Unlock()
	// Close transports before their SFTP child channels.
	for _, n := range network {
		if n.kind == "SSH" {
			_ = n.Close()
		}
	}
	for _, n := range network {
		_ = n.Close()
	}
	for _, c := range channels {
		c.close()
	}
	for _, s := range sockets {
		s.close()
	}
	for _, d := range databases {
		_ = d.close()
	}
}

// A negative timeout means wait until cancellation; zero means poll.
func operationContext(parent context.Context, args []Value, index int, fallback int64) (context.Context, context.CancelFunc, error) {
	ms := fallback
	if len(args) > index {
		if args[index].Kind != "int" {
			return nil, nil, fmt.Errorf("timeout_ms must be an integer")
		}
		ms = args[index].I
	}
	if ms < -1 || ms > 86400000 {
		return nil, nil, fmt.Errorf("timeout_ms must be -1 or between 0 and 86400000")
	}
	if ms == -1 {
		ctx, cancel := context.WithCancel(parent)
		return ctx, cancel, nil
	}
	ctx, cancel := context.WithTimeout(parent, time.Duration(ms)*time.Millisecond)
	return ctx, cancel, nil
}

func fields(entries ...Entry) Value {
	v := NewArray()
	for _, e := range entries {
		v.A.Set(e.Key, e.Value, false)
	}
	return v
}

func field(name string, value Value) Entry { return Entry{String(name), value} }
