package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestREPL(t *testing.T) {
	input := `$x=1;
function f($a) {
return $a+1;
}

echo f($x),":";
missing();
echo ++$x,":";
import "go/strings";
echo strings::ToUpper("yes");
:quit
`
	var out, errOut bytes.Buffer
	if code := repl(context.Background(), strings.NewReader(input), &out, &errOut, false); code != 0 {
		t.Fatal(code)
	}
	if out.String() != "2:2:YES" {
		t.Fatal(out.String())
	}
	if !strings.Contains(errOut.String(), "undefined function missing") {
		t.Fatal(errOut.String())
	}
}
func TestREPLPreload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "startup.php")
	source := `<?php
import "go/strings";
$n = 21;
define("STARTUP", "ready");
function twice($n) { return $n * 2; }
$where = __FILE__;
echo "loaded:";
`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	input := `echo twice($n), ":", strings::ToUpper(STARTUP), ":", $where, ":", __FILE__;
:reset
echo ":", isset($n), function_exists("twice");
:quit
`
	var out, errOut bytes.Buffer
	code := replWithPreload(context.Background(), strings.NewReader(input), &out, &errOut, false, false, nil, path)
	if code != 0 || errOut.Len() != 0 || out.String() != "loaded:42:READY:"+path+":<repl>:" {
		t.Fatalf("code %d, output %q, errors %s", code, &out, &errOut)
	}
}

func TestREPLPreloadFailureAndExit(t *testing.T) {
	for _, tc := range []struct {
		name, source, errorText string
		code                    int
	}{
		{"missing", "", "no-such-startup.php", 1},
		{"syntax", "<?php function broken( {", "preload", 1},
		{"runtime", "<?php missing();", "undefined function missing", 1},
		{"exit", "<?php exit(7);", "", 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "no-such-startup.php")
			if tc.source != "" {
				if err := os.WriteFile(path, []byte(tc.source), 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out, errOut bytes.Buffer
			code := replWithPreload(context.Background(), strings.NewReader("echo 'must not run';\n"), &out, &errOut, true, false, nil, path)
			if code != tc.code || out.Len() != 0 || !strings.Contains(errOut.String(), tc.errorText) {
				t.Fatalf("code %d, output %q, errors %s", code, &out, &errOut)
			}
		})
	}
}

func TestREPLClearPreservesSession(t *testing.T) {
	var out, errOut bytes.Buffer
	history := &replHistory{}
	input := "$n=42;\necho 'before';\nclear();\necho $n;\n:clear\necho $n;\n:quit\n"
	code := replWithHistory(context.Background(), strings.NewReader(input), &out, &errOut, true, false, history)
	if code != 0 || errOut.Len() != 0 || strings.Count(out.String(), "42") != 2 || strings.Count(out.String(), "\x1b[2J\x1b[Hphp > ") != 2 {
		t.Fatalf("code %d, output %q, errors %s", code, &out, &errOut)
	}
	if len(history.entries) != 6 || history.entries[0] != "$n=42;" {
		t.Fatalf("clear lost command history: %v", history.entries)
	}
}

func TestREPLCommandsAndEOF(t *testing.T) {
	for _, tc := range []struct {
		input, want string
		code        int
	}{
		{"$a=5;\n:reset\necho isset($a);\n:quit\n", "", 0},
		{"function nope(){\n:cancel\necho 'ok';\n", "ok", 0},
		{"echo 'last'", "last", 0},
		{"exit(3);\necho 'no';\n", "", 3},
		{"function unfinished(){\n", "", 1},
		{"$t=go_spawn(function($x){return $x*2;},21);\necho go_await($t);\n:quit\n", "42", 0},
		{"$t=go_spawn(function(){while(true){}});\n:reset\necho isset($t);\n:quit\n", "", 0},
	} {
		var out, errOut bytes.Buffer
		code := repl(context.Background(), strings.NewReader(tc.input), &out, &errOut, false)
		if code != tc.code || out.String() != tc.want {
			t.Errorf("%q: %d %q %s", tc.input, code, out.String(), &errOut)
		}
	}
}

func TestREPLCancelWhileReading(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- repl(ctx, reader, io.Discard, io.Discard, false) }()
	cancel()
	select {
	case code := <-done:
		if code != 130 {
			t.Fatal(code)
		}
	case <-time.After(time.Second):
		t.Fatal("REPL ignored cancellation while waiting for input")
	}
}

func TestREPLSaveTranscript(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session with spaces")
	source := "$x=1;\nmissing();\nfunction unfinished(){\n"
	input := source + ":cancel\n:reset\necho 'later';\n:save " + path + "\n:save " + path + "\n:quit\n"
	var out, errOut bytes.Buffer
	if code := repl(context.Background(), strings.NewReader(input), &out, &errOut, false); code != 0 {
		t.Fatal(code)
	}
	got, err := os.ReadFile(path + ".php")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "<?php\n"+source+"echo 'later';\n" {
		t.Fatalf("transcript: %q", got)
	}
	if !strings.Contains(errOut.String(), "file exists") {
		t.Fatalf("overwrite should fail: %s", &errOut)
	}
	if strings.Count(out.String(), "later") != 1 {
		t.Fatalf("save replayed PHP: %s", &out)
	}
}

func TestREPLControlOSaveAndResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partial.php")
	// Save without Enter, keep the unfinished line editable, cancel another save,
	// then save the completed transcript using the command form.
	input := "$n=4;\necho $nX\x0f" + path + "\n\x7f;\n\x0f\n:save\n" + path + ".complete\n:quit\n"
	var out, errOut bytes.Buffer
	if code := replWithTerminal(context.Background(), strings.NewReader(input), &out, &errOut, true, true); code != 0 {
		t.Fatal(code)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "<?php\n$n=4;\necho $nX\n" {
		t.Fatalf("partial transcript: %q", got)
	}
	got, err = os.ReadFile(path + ".complete.php")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "<?php\n$n=4;\necho $n;\n" {
		t.Fatalf("resumed transcript: %q", got)
	}
	if errOut.Len() != 0 || !strings.Contains(out.String(), "4\nphp >") || !strings.Contains(out.String(), "Save cancelled.") {
		t.Fatalf("%s / %s", &out, &errOut)
	}
}

func TestREPLSaveFailureAndPromptEOF(t *testing.T) {
	for _, input := range []string{":save\n", ":save\n\n:quit\n", ":save " + filepath.Join(t.TempDir(), "missing", "file.php") + "\necho 'alive';\n"} {
		var out, errOut bytes.Buffer
		if code := repl(context.Background(), strings.NewReader(input), &out, &errOut, false); code != 0 {
			t.Fatal(code)
		}
		if strings.Contains(input, "missing") && (!strings.Contains(errOut.String(), "php53: save:") || !strings.HasSuffix(out.String(), "alive")) {
			t.Fatalf("%s / %s", &out, &errOut)
		}
	}
}

func TestREPLTerminalEditing(t *testing.T) {
	var out, errOut bytes.Buffer
	input := "discard\x15echo 'éX\x7f';\x1b[A\n:quit\n"
	if code := replWithTerminal(context.Background(), strings.NewReader(input), &out, &errOut, true, true); code != 0 {
		t.Fatal(code)
	}
	if errOut.Len() != 0 || !strings.Contains(out.String(), "é\nphp >") {
		t.Fatalf("%s / %s", &out, &errOut)
	}
}

func TestREPLUnlimitedExecution(t *testing.T) {
	input := `function descend($n) { return $n > 0 ? 1 + descend($n - 1) : 0; }
function work() { $n=0; while($n<200000){$n++;} return $n; }
echo descend(2048), ":", work(), ":";
echo go_await(go_spawn("descend", 2048)), ":", go_await(go_spawn("work")), ":";
struct Walker { function walk($n) { return $n > 0 ? 1 + $this->walk($n - 1) : 0; } }
$w=new Walker(); echo $w->walk(1024), ":";
:reset
function again($n) { return $n > 0 ? 1 + again($n - 1) : 0; }
echo again(2048);
:quit
`
	var out, errOut bytes.Buffer
	code := repl(context.Background(), strings.NewReader(input), &out, &errOut, false)
	if code != 0 || errOut.Len() != 0 || out.String() != "2048:200000:2048:200000:1024:2048" {
		t.Fatalf("code %d, output %q, errors %s", code, &out, &errOut)
	}
}

func TestREPLUnlimitedPreload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preload.php")
	source := `<?php function descend($n){return $n>0 ? 1+descend($n-1) : 0;}
$depth=descend(2048); $n=0; while($n<200000){$n++;}`
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := replWithPreload(context.Background(), strings.NewReader("echo $depth, ':', $n;\n:quit\n"), &out, &errOut, false, false, nil, path)
	if code != 0 || errOut.Len() != 0 || out.String() != "2048:200000" {
		t.Fatalf("code %d, output %q, errors %s", code, &out, &errOut)
	}
}

func TestREPLUnlimitedExecutionCancellation(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		done <- repl(ctx, strings.NewReader("echo 'started'; while(true){}\n"), writer, io.Discard, false)
	}()
	// Synchronize with actual execution instead of cancelling before it starts.
	if _, err := io.ReadFull(reader, make([]byte, len("started"))); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case code := <-done:
		if code != 130 {
			t.Fatalf("expected cancellation exit 130, got %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("REPL ignored cancellation during unlimited execution")
	}
}
