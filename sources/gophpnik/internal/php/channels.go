package php

import (
	"context"
	"fmt"
	"sync"
)

type goChannel struct {
	values  chan Value
	done    chan struct{}
	closing sync.Once
	senders sync.RWMutex
}

func (c *goChannel) close() {
	c.closing.Do(func() {
		// Wake blocked senders before waiting for their read locks. Closing the
		// data channel only after they leave prevents send/close panics and races.
		close(c.done)
		c.senders.Lock()
		close(c.values)
		c.senders.Unlock()
	})
}

func (vm *VM) channelBuiltin(name string, args []Value) (Value, error) {
	if name == "go_channel" {
		capacity := int64(0)
		key := ""
		if len(args) > 0 {
			if args[0].Kind != "int" {
				return Value{}, fmt.Errorf("capacity must be an integer")
			}
			capacity = args[0].I
		}
		if capacity < 0 || capacity > 65536 {
			return Value{}, fmt.Errorf("capacity must be between 0 and 65536")
		}
		if len(args) > 1 {
			if args[1].Kind != "string" {
				return Value{}, fmt.Errorf("channel name must be a string")
			}
			key = args[1].S
		}
		if len(key) > 256 {
			return Value{}, fmt.Errorf("channel name exceeds 256 bytes")
		}
		r := vm.sharedTasks.resources
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed {
			return Value{}, context.Canceled
		}
		if c := r.namedChannels[key]; key != "" && c != nil {
			if int64(cap(c.values)) != capacity {
				return Value{}, fmt.Errorf("named channel already has capacity %d", cap(c.values))
			}
			return Value{Kind: "channel", channel: c}, nil
		}
		// Release closed anonymous handles from the owner's table on admission.
		for c := range r.channels {
			select {
			case <-c.done:
				isNamed := false
				for _, named := range r.namedChannels {
					if named == c {
						isNamed = true
						break
					}
				}
				if !isNamed {
					delete(r.channels, c)
				}
			default:
			}
		}
		if len(r.channels) >= 128 {
			return Value{}, fmt.Errorf("channel limit reached (128)")
		}
		c := &goChannel{values: make(chan Value, int(capacity)), done: make(chan struct{})}
		r.channels[c] = struct{}{}
		if key != "" {
			r.namedChannels[key] = c
		}
		return Value{Kind: "channel", channel: c}, nil
	}
	if args[0].Kind != "channel" || args[0].channel == nil {
		return Value{}, fmt.Errorf("expected GoChannel returned by go_channel()")
	}
	c := args[0].channel
	if name == "go_channel_close" {
		c.close()
		return Value{}, nil
	}
	if name == "go_channel_len" {
		return Int(int64(len(c.values))), nil
	}
	index := 1
	if name == "go_channel_send" {
		index = 2
	}
	ctx, cancel, err := operationContext(vm.ctx, args, index, -1)
	if err != nil {
		return Value{}, err
	}
	defer cancel()
	if err := vm.ctx.Err(); err != nil {
		return Value{}, err
	}
	poll := len(args) > index && args[index].I == 0
	if name == "go_channel_send" {
		// Freeze to plain data so channels work across different PHP programs;
		// channel/task/socket/database handles cannot be sent as message payloads.
		value, err := sharedData(args[1])
		if err != nil {
			return Value{}, err
		}
		c.senders.RLock()
		defer c.senders.RUnlock()
		select {
		case <-c.done:
			return Value{}, fmt.Errorf("send on closed channel")
		default:
		}
		if poll {
			select {
			case c.values <- value:
				return Bool(true), nil
			default:
				return Bool(false), nil
			}
		}
		select {
		case <-c.done:
			return Value{}, fmt.Errorf("send on closed channel")
		case c.values <- value:
			return Bool(true), nil
		case <-ctx.Done():
			if vm.ctx.Err() != nil {
				return Value{}, vm.ctx.Err()
			}
			return Bool(false), nil
		}
	}
	result := func(value Value, ok, timeout bool) Value {
		return fields(field("value", value), field("ok", Bool(ok)), field("closed", Bool(!ok && !timeout)), field("timeout", Bool(timeout)))
	}
	// Prefer already queued data and a drained closed channel over a timeout.
	select {
	case value, ok := <-c.values:
		return result(value, ok, false), nil
	default:
	}
	if poll {
		return result(Value{}, false, true), nil
	}
	select {
	case value, ok := <-c.values:
		return result(value, ok, false), nil
	case <-ctx.Done():
		if vm.ctx.Err() != nil {
			return Value{}, vm.ctx.Err()
		}
		return result(Value{}, false, true), nil
	}
}
