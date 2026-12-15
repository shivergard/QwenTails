package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"php53/internal/php"
)

func TestInactivityTouchReconfigureAndDisable(t *testing.T) {
	fired := make(chan string, 8)
	watcher := newREPLInactivity(context.Background(), php.ProcessTimeout{Type: "off"}, func() { fired <- "sound" }, func() { fired <- "exit" })
	defer watcher.stop()
	watcher.configure(php.ProcessTimeout{Type: "exit", TimeMs: 1000})
	watcher.mu.Lock()
	watcher.last = time.Now().Add(-time.Hour)
	watcher.mu.Unlock()
	watcher.touch()
	select {
	case event := <-fired:
		t.Fatalf("touch failed: %s", event)
	case <-time.After(25 * time.Millisecond):
	}
	watcher.configure(php.ProcessTimeout{Type: "sound", TimeMs: 10})
	for i := 0; i < 2; i++ {
		select {
		case event := <-fired:
			if event != "sound" {
				t.Fatal(event)
			}
		case <-time.After(time.Second):
			t.Fatal("bell did not repeat")
		}
	}
	watcher.configure(php.ProcessTimeout{Type: "off"})
	// A previously committed bell may already be queued; no further bell is due.
	for len(fired) > 0 {
		<-fired
	}
	select {
	case event := <-fired:
		t.Fatalf("disabled timer fired: %s", event)
	case <-time.After(30 * time.Millisecond):
	}
	watcher.configure(php.ProcessTimeout{Type: "exit", TimeMs: 10})
	select {
	case <-fired:
	case <-time.After(time.Second):
		t.Fatal("exit timer did not fire")
	}
	if watcher.action() != "exit" {
		t.Fatal(watcher.action())
	}
}

func TestREPLTimeoutStopsForegroundAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "functions.db")
	t.Setenv("GOPHPNIK_FUNCTION_DB", path)
	var out, errors bytes.Buffer
	code := repl(context.Background(), strings.NewReader("timeoutProcess(\"exit\",20); while(true){}\n"), &out, &errors, true)
	if code != 124 || !strings.Contains(errors.String(), "inactivity timeout") {
		t.Fatalf("code=%d error=%s", code, &errors)
	}
	// A fresh interactive session checks the saved policy even before any input.
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	errors.Reset()
	code = repl(context.Background(), reader, io.Discard, &errors, true)
	if code != 124 {
		t.Fatalf("restart code=%d errors=%s", code, &errors)
	}
	// Piped batch input remains unlimited even with an interactive policy saved.
	out.Reset()
	errors.Reset()
	code = repl(context.Background(), strings.NewReader("echo 42;\n"), &out, &errors, false)
	if code != 0 || out.String() != "42" {
		t.Fatalf("batch code=%d output=%s", code, &out)
	}
}

func TestREPLPoweroffIsDeferredToHost(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", filepath.Join(t.TempDir(), "functions.db"))
	requested := false
	code := replWithProcessTimeout(context.Background(), strings.NewReader("timeoutProcess(\"poweroff\",10);while(true){}\n"), io.Discard, io.Discard, true, false, nil, "", nil, nil, func() { requested = true })
	if code != 124 || !requested {
		t.Fatalf("code=%d requested=%v", code, requested)
	}
}
