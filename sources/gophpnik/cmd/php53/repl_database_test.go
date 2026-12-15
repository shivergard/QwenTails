package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"php53/internal/boltview"
)

func TestREPLDatabaseViewer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "functions.db")
	t.Setenv("GOPHPNIK_FUNCTION_DB", path)
	t.Setenv("PHP53_HISTORY_FILE", filepath.Join(t.TempDir(), "history.jsonl"))
	old := runDatabaseViewer
	t.Cleanup(func() { runDatabaseViewer = old })
	called := false
	runDatabaseViewer = func(_ context.Context, _ io.Reader, _ io.Writer, options boltview.Options) error {
		called = true
		if options.Path != path {
			t.Fatal(options.Path)
		}
		entries, err := options.List(path, nil)
		if err != nil || len(entries) != 2 {
			t.Fatal(entries, err)
		}
		value, err := options.Read(path, []string{"data"}, "key")
		if err != nil {
			t.Fatal(err)
		}
		return options.Save(path, []string{"data"}, "key", value, []byte("new"))
	}
	var out, errs bytes.Buffer
	input := `function f(){return 1;}storeFunction("f");` + "\n" + `$db=bolt_open(getenv("GOPHPNIK_FUNCTION_DB"));bolt_put($db,"data","key","old");` + "\n" + `boltDbView;` + "\n" + `echo "RESULT=",bolt_get($db,"data","key");bolt_close($db);` + "\n:quit\n"
	code := replWithTerminal(context.Background(), strings.NewReader(input), &out, &errs, true, true)
	if code != 0 || !called || errs.Len() != 0 || !strings.Contains(out.String(), "RESULT=new") {
		t.Fatal(code, called, out.String(), errs.String())
	}
}
