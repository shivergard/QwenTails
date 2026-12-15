package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
)

type replSignalWriter struct {
	bytes.Buffer
	signals chan os.Signal
}

func (w *replSignalWriter) Write(p []byte) (int, error) {
	if strings.Contains(string(p), "started") {
		w.signals <- os.Interrupt
	}
	return w.Buffer.Write(p)
}

func TestREPLInterruptKeepsSession(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	signals := make(chan os.Signal, 1)
	out := &replSignalWriter{signals: signals}
	var errors bytes.Buffer
	input := "$n=41; function answer(){return $n+1;} echo 'started'; while(true){}\necho answer();\necho 'started'; go_channel_receive(go_channel());\necho answer();\nexit(7);\n"
	code := replWithInterrupts(context.Background(), strings.NewReader(input), out, &errors, false, false, nil, "", nil, signals)
	if code != 7 || out.String() != "started42started42" || strings.Count(errors.String(), "canceled") != 2 {
		t.Fatalf("code=%d output=%q errors=%q", code, out.String(), errors.String())
	}
}

func TestREPLControlCDiscardsMultiline(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	var out, errors bytes.Buffer
	code := replWithTerminal(context.Background(), strings.NewReader("$n=7;\nif(true){\n$n=8;\n\x03echo $n;\ndie;\n"), &out, &errors, true, true)
	if code != 0 || errors.Len() != 0 || !strings.Contains(out.String(), "\n7\n") {
		t.Fatalf("code=%d output=%q errors=%q", code, out.String(), errors.String())
	}
}
