package main

import (
	"context"
	"sync"

	"php53/internal/php"
)

// Only the foreground operation owns this slot. A signal never reads or
// mutates the VM itself, and an interrupt cannot poison the next operation.
type replForeground struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (f *replForeground) begin(parent context.Context) (context.Context, func()) {
	f.mu.Lock()
	ctx, cancel := context.WithCancel(parent)
	f.cancel = cancel
	f.mu.Unlock()
	return ctx, func() {
		f.mu.Lock()
		f.cancel = nil
		cancel()
		f.mu.Unlock()
	}
}

func (f *replForeground) interrupt() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancel != nil {
		f.cancel()
	}
}

func (w *replWorkspace) read(reader *replReader, initial string, cursor int, save bool) (string, bool, error) {
	ctx, finish := w.foreground.begin(w.ctx)
	defer finish()
	return reader.read(ctx, initial, cursor, save)
}

func (w *replWorkspace) eval(source string) (php.Result, error) {
	ctx, finish := w.foreground.begin(w.ctx)
	defer finish()
	return (*w.session).EvalContext(ctx, source)
}
