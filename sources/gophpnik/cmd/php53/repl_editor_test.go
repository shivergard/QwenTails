package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestREPLCursorAndHistory(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"insert", "ac\x1b[Db\n", "abc"},
		{"right", "abcd\x1b[D\x1b[DX\x1b[CY\n", "abXcYd"},
		{"backspace", "abcD\x1b[D\x1b[D\x7fz\n", "azcD"},
		{"delete", "abcd\x1b[H\x1b[C\x1b[3~\n", "acd"},
		{"unicode", "é界z\x1b[D\x1b[D🙂\x1b[C!\n", "é🙂界!z"},
		{"draft", "draft\x1b[D\x1b[D\x1b[A\x1b[A\x1b[B\x1b[BX\n", "draXft"},
		{"history_edits", "\x1b[A\x1b[DZ\x1b[A\x1b[B\n", "seconZd"},
		{"home_end", "bc\x1b[Ha\x1b[Fd\n", "abcd"},
		{"bounds", "\x1b[D\x1b[C\x1b[A\x1b[A\x1b[A\n", "first"},
		{"long_line", strings.Repeat("x", 200) + "\x1b[Hy\x1b[Fz\n", "y" + strings.Repeat("x", 200) + "z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			r := newREPLReader(strings.NewReader(tc.input), &out, true)
			defer close(r.done)
			r.history = &replHistory{entries: []string{"first", "second"}}
			r.prompt = "php > "
			r.columns = 40
			got, save, err := r.read(context.Background(), "", 0, true)
			if err != nil || save || got != tc.want {
				t.Fatalf("got %q save=%v err=%v; want %q", got, save, err, tc.want)
			}
			if !reflect.DeepEqual(r.history.entries, []string{"first", "second"}) {
				t.Fatal("editing changed stored history")
			}
		})
	}
}

func TestREPLHistoryPersistsImmediately(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "history.jsonl")
	first, err := loadREPLHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = first.add("echo 'one';"); err != nil {
		t.Fatal(err)
	}
	second, err := loadREPLHistory(path)
	if err != nil || !reflect.DeepEqual(second.entries, first.entries) {
		t.Fatalf("reopen: %v %v", second.entries, err)
	}
	if err = second.add("echo 'two';"); err != nil {
		t.Fatal(err)
	}
	if err = first.add("echo 'three';"); err != nil {
		t.Fatal(err)
	}
	if err = first.add(":quit"); err != nil {
		t.Fatal(err)
	}
	reopened, err := loadREPLHistory(path)
	if err != nil || !reflect.DeepEqual(reopened.entries, []string{"echo 'one';", "echo 'two';", "echo 'three';"}) {
		t.Fatalf("shared history: %v %v", reopened.entries, err)
	}
	t.Setenv("PHP53_HISTORY_FILE", path)
	if got, err := defaultREPLHistoryPath(); err != nil || got != path {
		t.Fatalf("override: %q %v", got, err)
	}
}

func TestREPLHistoryMalformedAndUnavailable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history")
	if err := os.WriteFile(path, []byte("\"echo 1;\"\nmalformed\n\"echo 2;\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := loadREPLHistory(path)
	if err == nil || !reflect.DeepEqual(h.entries, []string{"echo 1;", "echo 2;"}) {
		t.Fatalf("load: %v %v", h.entries, err)
	}
	h.path = filepath.Join(path, "not-a-directory")
	var out, errOut bytes.Buffer
	if code := replWithHistory(context.Background(), strings.NewReader("echo 'still running';\n:quit\n"), &out, &errOut, false, false, h); code != 0 {
		t.Fatal(code)
	}
	if out.String() != "still running" || !strings.Contains(errOut.String(), "php53: history:") {
		t.Fatalf("%s / %s", &out, &errOut)
	}
}

func TestREPLSaveKeepsCursorAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cursor.php")
	input := "echo 'ac';\x1b[D\x1b[D\x1b[D\x0f" + path + "\nb\n:quit\n"
	h := &replHistory{}
	var out, errOut bytes.Buffer
	if code := replWithHistory(context.Background(), strings.NewReader(input), &out, &errOut, true, true, h); code != 0 {
		t.Fatal(code)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "<?php\necho 'ac';\n" {
		t.Fatalf("saved: %q %v", got, err)
	}
	if !reflect.DeepEqual(h.entries, []string{"echo 'abc';"}) {
		t.Fatalf("history leaked filename or partial input: %v", h.entries)
	}
	if errOut.Len() != 0 || !strings.Contains(out.String(), "abc\nphp > ") {
		t.Fatalf("%s / %s", &out, &errOut)
	}
}
