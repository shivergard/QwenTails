package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"php53/internal/php"
)

// The watcher only handles input timestamps and cancellation. It never accesses
// the VM, executes PHP, or writes into an editor's mutable state.
type replInactivity struct {
	mu      sync.Mutex
	setting php.ProcessTimeout
	last    time.Time
	fired   string
	stopped bool
	changed chan struct{}
	done    chan struct{}
	cancel  context.CancelFunc
	sound   func()
	exit    func()
}

func newREPLInactivity(parent context.Context, setting php.ProcessTimeout, sound, exit func()) *replInactivity {
	ctx, cancel := context.WithCancel(parent)
	t := &replInactivity{setting: setting, last: time.Now(), changed: make(chan struct{}, 1), done: make(chan struct{}), cancel: cancel, sound: sound, exit: exit}
	go t.run(ctx)
	return t
}
func (t *replInactivity) wake() {
	select {
	case t.changed <- struct{}{}:
	default:
	}
}
func (t *replInactivity) touch() {
	t.mu.Lock()
	t.last = time.Now()
	t.mu.Unlock()
	t.wake()
}
func (t *replInactivity) configure(setting php.ProcessTimeout) {
	t.mu.Lock()
	t.setting = setting
	t.last = time.Now()
	t.mu.Unlock()
	t.wake()
}
func (t *replInactivity) action() string { t.mu.Lock(); defer t.mu.Unlock(); return t.fired }
func (t *replInactivity) stop() {
	t.mu.Lock()
	t.stopped = true
	t.mu.Unlock()
	t.cancel()
	<-t.done
}
func (t *replInactivity) run(ctx context.Context) {
	defer close(t.done)
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		t.mu.Lock()
		enabled := t.setting.TimeMs > 0 && t.setting.Type != "off" && !t.stopped
		delay := time.Until(t.last.Add(time.Duration(t.setting.TimeMs) * time.Millisecond))
		t.mu.Unlock()
		timer.Stop()
		var tick <-chan time.Time
		if enabled {
			timer.Reset(max(delay, 0))
			tick = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case <-t.changed:
			continue
		case <-tick:
			t.mu.Lock()
			// Recheck after waking: a key or configuration change can race the timer.
			if t.stopped || ctx.Err() != nil || t.setting.TimeMs == 0 || time.Since(t.last) < time.Duration(t.setting.TimeMs)*time.Millisecond {
				t.mu.Unlock()
				continue
			}
			action := t.setting.Type
			t.last = time.Now()
			if action != "sound" {
				t.fired = action
			}
			t.mu.Unlock()
			if action == "sound" {
				if t.sound != nil {
					t.sound()
				}
				continue
			}
			if t.exit != nil {
				t.exit()
			}
			return
		}
	}
}

// Match GMan: request host shutdown only on Linux as root, otherwise exit the
// application. Never invoke sudo, an interactive password prompt, or a shell.
func requestREPLPoweroff() error {
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return fmt.Errorf("poweroff requires Linux root; GoPHPnik exited instead")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "poweroff").Run()
}
