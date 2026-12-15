package php

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

const websocketMessageLimit = 1 << 20

type webSocket struct {
	conn           *websocket.Conn
	owner          *runtimeResources
	reader, writer sync.Mutex
	closing        sync.Once
}

func (s *webSocket) close() {
	s.closing.Do(func() {
		_ = s.conn.Close()
		s.owner.mu.Lock()
		delete(s.owner.sockets, s)
		s.owner.mu.Unlock()
	})
}

func (r *runtimeResources) socket(conn *websocket.Conn) (*webSocket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || len(r.sockets) >= 128 {
		_ = conn.Close()
		return nil, fmt.Errorf("socket registry closed or connection limit reached (128)")
	}
	conn.SetReadLimit(websocketMessageLimit)
	s := &webSocket{conn: conn, owner: r}
	r.sockets[s] = struct{}{}
	return s, nil
}

func (vm *VM) websocketBuiltin(name string, args []Value) (Value, error) {
	if err := vm.ctx.Err(); err != nil {
		return Value{}, err
	}
	if name == "websocket_accept" {
		if vm.websocketUpgrade == nil {
			return Value{}, fmt.Errorf("only available in the originating HTTP request")
		}
		if vm.accepted != nil {
			return Value{}, fmt.Errorf("request already upgraded")
		}
		conn, err := vm.websocketUpgrade()
		if err != nil {
			return Value{}, err
		}
		s, err := vm.sharedTasks.resources.socket(conn)
		if err != nil {
			return Value{}, err
		}
		vm.accepted = s
		return Value{Kind: "websocket", socket: s}, nil
	}
	if name == "websocket_connect" {
		if args[0].Kind != "string" {
			return Value{}, fmt.Errorf("URL must be a string")
		}
		u, err := url.Parse(args[0].S)
		if err != nil || u.Host == "" || (u.Scheme != "ws" && u.Scheme != "wss") {
			return Value{}, fmt.Errorf("expected ws:// or wss:// URL")
		}
		headers := make(http.Header)
		if len(args) > 1 {
			if args[1].Kind != "array" {
				return Value{}, fmt.Errorf("headers must be an associative array")
			}
			if len(args[1].A.Entries) > 64 {
				return Value{}, fmt.Errorf("too many headers")
			}
			for _, entry := range args[1].A.Entries {
				if entry.Key.Kind != "string" || entry.Value.Kind != "string" || !validHeaderName(entry.Key.S) {
					return Value{}, fmt.Errorf("headers require string names and values")
				}
				headers.Set(entry.Key.S, entry.Value.S)
			}
		}
		ctx, cancel, err := operationContext(vm.ctx, args, 2, 10000)
		if err != nil {
			return Value{}, err
		}
		defer cancel()
		dialer := *websocket.DefaultDialer
		conn, response, err := dialer.DialContext(ctx, args[0].S, headers)
		if err != nil {
			if response != nil && response.Body != nil {
				_ = response.Body.Close()
			}
			return Value{}, err
		}
		s, err := vm.sharedTasks.resources.socket(conn)
		if err != nil {
			return Value{}, err
		}
		return Value{Kind: "websocket", socket: s}, nil
	}
	if args[0].Kind != "websocket" || args[0].socket == nil {
		return Value{}, fmt.Errorf("expected WebSocket handle")
	}
	s := args[0].socket
	if name == "websocket_close" {
		_ = s.conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(100*time.Millisecond))
		s.close()
		return Value{}, nil
	}
	index := 1
	fallback := int64(-1)
	if name == "websocket_send" {
		index = 3
		fallback = 30000
	}
	ctx, cancel, err := operationContext(vm.ctx, args, index, fallback)
	if err != nil {
		return Value{}, err
	}
	defer cancel()
	// Closing the socket interrupts pending network I/O, including when this
	// caller is queued behind another reader/writer. No watcher goroutine leaks.
	stop := context.AfterFunc(ctx, s.close)
	defer stop()
	deadline, _ := ctx.Deadline()
	if name == "websocket_send" {
		if args[1].Kind != "string" {
			return Value{}, fmt.Errorf("message must be a string")
		}
		binary := len(args) > 2 && args[2].Truth()
		if len(args[1].S) > websocketMessageLimit {
			return Value{}, fmt.Errorf("message exceeds 1 MiB")
		}
		if !binary && !utf8.ValidString(args[1].S) {
			return Value{}, fmt.Errorf("text message must be valid UTF-8; use binary=true for bytes")
		}
		s.writer.Lock()
		defer s.writer.Unlock()
		if err := ctx.Err(); err != nil {
			return Value{}, err
		}
		kind := websocket.TextMessage
		if binary {
			kind = websocket.BinaryMessage
		}
		_ = s.conn.SetWriteDeadline(deadline)
		if err := s.conn.WriteMessage(kind, []byte(args[1].S)); err != nil {
			s.close()
			return Value{}, err
		}
		return Bool(true), nil
	}
	s.reader.Lock()
	defer s.reader.Unlock()
	if err := ctx.Err(); err != nil {
		return Value{}, err
	}
	_ = s.conn.SetReadDeadline(deadline)
	kind, data, err := s.conn.ReadMessage()
	if err != nil {
		s.close()
		if ctx.Err() != nil {
			return Value{}, ctx.Err()
		}
		if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
			return Bool(false), nil
		}
		return Value{}, err
	}
	label := "text"
	if kind == websocket.BinaryMessage {
		label = "binary"
	} else if !utf8.Valid(data) {
		s.close()
		return Value{}, fmt.Errorf("received invalid UTF-8 text message")
	}
	return fields(field("type", String(label)), field("data", String(string(data)))), nil
}
