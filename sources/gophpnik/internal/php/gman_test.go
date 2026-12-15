package php

import (
	"io"
	"strings"
	"testing"
)

func TestGManBuiltinHostAndWorkerIsolation(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	p, err := Compile(`gman();`, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Run(p, Options{Stdout: io.Discard}); err == nil || !strings.Contains(err.Error(), "interactive REPL") {
		t.Fatal(err)
	}
	calls := 0
	s := NewSession(Options{Stdout: io.Discard, GMan: func(string) error { calls++; return nil }})
	defer s.Close()
	if _, err = s.Eval(`gman();`); err != nil || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	_, err = s.Eval(`$task=go_spawn(function(){gman();}); go_await($task);`)
	if err == nil || calls != 1 {
		t.Fatalf("worker opened editor: calls=%d err=%v", calls, err)
	}
	if _, err = s.Eval(`gman(1);`); err == nil {
		t.Fatal("extra argument accepted")
	}
}
