package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"php53/internal/gman"
	"php53/internal/php"
)

func workspaceTest(t *testing.T) *replWorkspace {
	t.Helper()
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w := &replWorkspace{ctx: ctx, open: true, history: &replHistory{}, transcript: &strings.Builder{}, pending: &strings.Builder{}, route: &replRoute{destination: io.Discard}, errorRoute: &replRoute{destination: io.Discard}}
	w.options = php.Options{Context: ctx, Stdout: w.route, Stderr: w.errorRoute, MaxCallDepth: -1, GMan: func(string) error {
		if !w.replaying {
			w.open = !w.open
		}
		return nil
	}}
	session := php.NewSession(w.options)
	w.session = &session
	t.Cleanup(func() { (*w.session).Close() })
	return w
}
func TestGManApplyRebuildsMemoryAndReplacesFunctions(t *testing.T) {
	w := workspaceTest(t)
	if r := w.execute(`$n=1; $removed=42; function value(){return $n;}`); r.Err != nil {
		t.Fatal(r.Err)
	}
	source := `$n=9; function value(){return $n*2;} gman();`
	if r := w.apply(source); r.Err != nil || r.Close {
		t.Fatalf("apply = %+v", r)
	}
	result, err := (*w.session).Eval(`return value();`)
	if err != nil || result.Value.Integer() != 18 {
		t.Fatalf("updated function = %+v, %v", result, err)
	}
	if strings.Contains((*w.session).InspectVariables(), "$removed") {
		t.Fatal("removed assignment survived rebuild")
	}
	if w.transcript.String() != source+"\n" {
		t.Fatal("edited source was not installed")
	}
}
func TestGManFailedEditPreservesEnvironment(t *testing.T) {
	w := workspaceTest(t)
	w.execute(`$n=7;`)
	for _, source := range []string{`$n=;`, `$n=99; no_such_function();`, `$n=99; exit(0);`} {
		if r := w.apply(source); r.Err == nil {
			t.Fatalf("accepted %q", source)
		}
		result, err := (*w.session).Eval(`return $n;`)
		if err != nil || result.Value.Integer() != 7 {
			t.Fatalf("failed save changed environment: %+v %v", result, err)
		}
		if w.transcript.String() != "$n=7;\n" {
			t.Fatal("failed save replaced transcript")
		}
	}
}
func TestGManApplyUsesPreloadWithoutSessionFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	w := workspaceTest(t)
	w.preloadSource = `<?php $seed=4; function seed(){return $seed;}`
	w.preloadFilename = filepath.Join(dir, "startup.php")
	if r := w.apply(`$answer=seed()+5;`); r.Err != nil {
		t.Fatal(r.Err)
	}
	result, err := (*w.session).Eval(`return $answer;`)
	if err != nil || result.Value.Integer() != 9 {
		t.Fatalf("preload = %+v %v", result, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("session save wrote files: %v %v", files, err)
	}
}
func TestGManCommandsAndToggle(t *testing.T) {
	w := workspaceTest(t)
	var output bytes.Buffer
	w.route.destination = &output
	w.execute(`$n=5;`)
	for _, command := range []string{":vars", ":help strlen"} {
		if r := w.execute(command); r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	if !strings.Contains(output.String(), "$n") || !strings.Contains(output.String(), "strlen") {
		t.Fatal(output.String())
	}
	if strings.Contains(w.transcript.String(), ":vars") {
		t.Fatal("meta command exported as PHP")
	}
	if r := w.execute(`gman();`); !r.Close || r.Err != nil {
		t.Fatalf("toggle = %+v", r)
	}
}
func TestGManREPLReturnsToUpdatedSession(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	old := runGMan
	t.Cleanup(func() { runGMan = old })
	called := false
	runGMan = func(_ context.Context, _ io.Reader, _ io.Writer, opts gman.Options) (gman.Result, error) {
		called = true
		if !strings.Contains(opts.Source, "$n=1;") || !strings.Contains(opts.Source, "gman();") {
			t.Fatalf("source = %q", opts.Source)
		}
		reply := opts.Apply(`$n=42; function answer(){return $n;}`)
		if reply.Err != nil {
			t.Fatal(reply.Err)
		}
		reply = opts.Execute(`gman();`)
		if reply.Err != nil || !reply.Close {
			t.Fatalf("close = %+v", reply)
		}
		return gman.Result{Draft: reply.Source}, nil
	}
	var out, errs bytes.Buffer
	code := replWithTerminal(context.Background(), strings.NewReader("$n=1;\ngman();\necho answer();\n:quit\n"), &out, &errs, true, true)
	if code != 0 || !called || errs.Len() != 0 || !strings.Contains(out.String(), "42") {
		t.Fatalf("code=%d called=%v output=%q errors=%q", code, called, out.String(), errs.String())
	}
}
func TestGManRejectsPipedInput(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	var out, errs bytes.Buffer
	repl(context.Background(), strings.NewReader("gman();\n"), &out, &errs, false)
	if !strings.Contains(errs.String(), "interactive terminal") {
		t.Fatal(errs.String())
	}
}

func TestGManStoredFunctionEditor(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", filepath.Join(t.TempDir(), "functions.db"))
	t.Setenv("PHP53_HISTORY_FILE", filepath.Join(t.TempDir(), "history.jsonl"))
	old := runGMan
	t.Cleanup(func() { runGMan = old })
	called := false
	runGMan = func(_ context.Context, _ io.Reader, _ io.Writer, opts gman.Options) (gman.Result, error) {
		called = true
		if opts.FunctionName != "answer" || !strings.Contains(opts.Source, "function answer") || strings.Contains(opts.Source, "$seed=7") {
			t.Fatalf("wrong buffer: %+v", opts)
		}
		reply := opts.Apply(`function answer(){return $seed*3;}`)
		if reply.Err != nil || !strings.Contains(reply.Status, "reloaded") {
			t.Fatalf("save: %+v", reply)
		}
		reply = opts.Execute(`echo "LIVE=",answer();`)
		if reply.Err != nil || strings.Contains(reply.Source, "LIVE=") {
			t.Fatalf("command changed function buffer: %+v", reply)
		}
		reply = opts.Execute(`gman();`)
		if reply.Err != nil || !reply.Close {
			t.Fatalf("close: %+v", reply)
		}
		return gman.Result{Draft: reply.Source}, nil
	}
	var out, errs bytes.Buffer
	input := "$seed=7; function answer(){return $seed;}storeFunction(\"answer\");\ngman(\"answer\");\necho \"AFTER=\",answer();\n:quit\n"
	code := replWithTerminal(context.Background(), strings.NewReader(input), &out, &errs, true, true)
	if code != 0 || !called || errs.Len() != 0 || !strings.Contains(out.String(), "LIVE=21") || !strings.Contains(out.String(), "AFTER=21") {
		t.Fatalf("code=%d called=%v output=%q errors=%q", code, called, out.String(), errs.String())
	}
	s := php.NewSession(php.Options{Stdout: io.Discard})
	defer s.Close()
	result, err := s.Eval(`$seed=2;return answer();`)
	if err != nil || result.Value.Integer() != 6 {
		t.Fatal(result, err)
	}
}

func TestGManEmptyDraftSurvivesToggle(t *testing.T) {
	w := workspaceTest(t)
	w.execute(`$n=1;`)
	old := runGMan
	t.Cleanup(func() { runGMan = old })
	count := 0
	runGMan = func(_ context.Context, _ io.Reader, _ io.Writer, opts gman.Options) (gman.Result, error) {
		count++
		if count == 2 && opts.Draft != "" {
			t.Fatalf("empty draft replaced with %q", opts.Draft)
		}
		return gman.Result{Draft: ""}, nil
	}
	reader := newREPLReader(strings.NewReader(""), io.Discard, true)
	defer close(reader.done)
	if err := w.run(reader, io.Discard); err != nil {
		t.Fatal(err)
	}
	w.open = true
	if err := w.run(reader, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestGManTokenReaderPreservesEscapeAndUTF8(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	text := "\x1b[200~" + strings.Repeat("é界", 100) + "\x1b[201~\x1b[D"
	reader := newREPLReader(strings.NewReader(text), io.Discard, true)
	defer close(reader.done)
	input := &replTokenInput{ctx: ctx, reader: reader}
	var got bytes.Buffer
	buffer := make([]byte, 256)
	for {
		n, err := input.Read(buffer)
		got.Write(buffer[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if got.String() != text {
		t.Fatal("terminal token bridge dropped bytes")
	}
}

func TestGManApplyResolvesPreloadedGoImports(t *testing.T) {
	w := workspaceTest(t)
	w.preloadSource = `<?php import "go/strings";`
	w.preloadFilename = "startup.php"
	if reply := w.apply(`$answer=strings::ToUpper("hello");`); reply.Err != nil {
		t.Fatal(reply.Err)
	}
	result, err := (*w.session).Eval(`return $answer;`)
	if err != nil || result.Value.Text() != "HELLO" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

type interruptWorkspaceWriter struct{ workspace *replWorkspace }

func (w interruptWorkspaceWriter) Write(p []byte) (int, error) {
	w.workspace.foreground.interrupt()
	return len(p), nil
}

func TestGManInterruptedApplyPreservesEnvironment(t *testing.T) {
	w := workspaceTest(t)
	if _, err := (*w.session).Eval(`$n=7;`); err != nil {
		t.Fatal(err)
	}
	w.route.destination = interruptWorkspaceWriter{w}
	reply := w.apply(`$n=99; echo "started"; while(true){}`)
	if reply.Err == nil || !strings.Contains(reply.Err.Error(), "canceled") {
		t.Fatalf("reply: %+v", reply)
	}
	result, err := w.eval(`return $n;`)
	if err != nil || result.Value.Text() != "7" {
		t.Fatalf("environment: %+v %v", result, err)
	}
	if w.ctx.Err() != nil {
		t.Fatal("interrupt canceled the workspace")
	}
}
