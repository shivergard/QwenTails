package php

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

// File handles share a cursor across aliases/workers. The opening VM owns their
// lifetime; detached workers should open their own files.
type fileStream struct {
	mu          sync.Mutex
	file        *os.File
	reader      *bufio.Reader
	eof, closed bool
}

func (f *fileStream) close() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	f.closed = true
	return f.file.Close() == nil
}

func (vm *VM) fileBuiltin(name string, args []Value) (Value, error) {
	if err := vm.ctx.Err(); err != nil {
		return Value{}, err
	}
	if name == "fopen" {
		path, mode := args[0].Text(), args[1].Text()
		// This first streaming API is deliberately read-only and local.
		if mode != "r" && mode != "rb" && mode != "rt" {
			return Bool(false), nil
		}
		if strings.Contains(path, "://") {
			return Bool(false), nil
		}
		resolved := vm.filePath(path)
		info, err := os.Stat(resolved)
		if err != nil || !info.Mode().IsRegular() {
			return Bool(false), nil
		}
		f, err := os.Open(resolved)
		if err != nil {
			return Bool(false), nil
		}
		info, err = f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			f.Close()
			return Bool(false), nil
		}
		stream := &fileStream{file: f, reader: bufio.NewReaderSize(f, 32*1024)}
		// Prune explicitly closed handles, including closes performed by workers.
		for previous := range vm.files {
			previous.mu.Lock()
			closed := previous.closed
			previous.mu.Unlock()
			if closed {
				delete(vm.files, previous)
			}
		}
		vm.files[stream] = struct{}{}
		return Value{Kind: "file", stream: stream}, nil
	}
	if args[0].Kind != "file" || args[0].stream == nil {
		return Bool(false), nil
	}
	f := args[0].stream
	if name == "fclose" {
		return Bool(f.close()), nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return Bool(false), nil
	}
	if name == "feof" {
		return Bool(f.eof), nil
	}
	limit := int64(-1)
	if len(args) == 2 {
		limit = args[1].Integer() - 1
		if args[1].Integer() <= 1 {
			return Bool(false), nil
		}
	}
	var line strings.Builder
	for limit < 0 || int64(line.Len()) < limit {
		if line.Len()%4096 == 0 {
			if err := vm.ctx.Err(); err != nil {
				return Value{}, err
			}
		}
		ch, err := f.reader.ReadByte()
		if err != nil {
			if err != io.EOF {
				return Value{}, fmt.Errorf("read file: %w", err)
			}
			f.eof = true
			break
		}
		line.WriteByte(ch)
		if ch == '\n' {
			break
		}
	}
	if line.Len() == 0 {
		return Bool(false), nil
	}
	return String(line.String()), nil
}
