//go:build !js && !wasip1 && !plan9

package php

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func functionStoreTestPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "functions.db")
	t.Setenv("GOPHPNIK_FUNCTION_DB", path)
	return path
}

func functionStoreSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession(Options{Stdout: io.Discard, Stderr: io.Discard})
	t.Cleanup(s.Close)
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	return s
}

func functionStoreEval(t *testing.T, s *Session, source string) Value {
	t.Helper()
	result, err := s.Eval(source)
	if err != nil {
		t.Fatalf("%s: %v", source, err)
	}
	return result.Value
}

func TestFunctionStoreLifecycle(t *testing.T) {
	path := functionStoreTestPath(t)
	s := functionStoreSession(t)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("initialization created an empty database", err)
	}
	if !functionStoreEval(t, s, `function greet($name="world"){return "hello ".$name;} return storeFunction("greet");`).Truth() {
		t.Fatal("store failed")
	}
	other := functionStoreSession(t) // First session remains open: no retained lock.
	if got := functionStoreEval(t, other, `return greet();`).S; got != "hello world" {
		t.Fatal(got)
	}
	functionStoreEval(t, s, `function greet($name="world"){return "new ".$name;} storeFunction("GREET");`)
	if got := functionStoreEval(t, other, `return greet();`).S; got != "hello world" {
		t.Fatal("existing session was unexpectedly changed", got)
	}
	third := functionStoreSession(t)
	if got := functionStoreEval(t, third, `return greet("friend");`).S; got != "new friend" {
		t.Fatal(got)
	}
	if !functionStoreEval(t, third, `return unstoreFunction("\\GrEeT");`).Truth() {
		t.Fatal("delete failed")
	}
	if functionStoreEval(t, third, `return unstoreFunction("greet");`).Truth() {
		t.Fatal("missing entry reported removed")
	}
	if got := functionStoreEval(t, third, `return greet();`).S; got != "new world" {
		t.Fatal("delete unloaded current function", got)
	}
	if functionStoreEval(t, functionStoreSession(t), `return function_exists("greet");`).Truth() {
		t.Fatal("deleted function autoloaded")
	}
}

func TestFunctionStoreAliasesClosuresAndImports(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `
import "go/strings";
function original($n=4){return $n<2?1:$n*original($n-1);}
function factory($prefix="hi"){return function($name)use($prefix){return strings::ToUpper($prefix." ".$name);};}
function literal(){return "literal";}
function identity(){return __FUNCTION__;}
storeFunction("factorial","original");storeFunction("maker","factory");
storeFunction("literalAlias","literal");storeFunction("identityAlias","identity");
`)
	other := functionStoreSession(t)
	for _, tc := range []struct{ source, want string }{
		{`return factorial();`, "24"},
		{`$f=maker("hello");return $f("friend");`, "HELLO FRIEND"},
		{`return literalAlias();`, "literal"},
		{`return identityAlias();`, "identityAlias"},
		{`return function_exists("original");`, ""},
	} {
		if got := functionStoreEval(t, other, tc.source).Text(); got != tc.want {
			t.Fatalf("%s: %q, want %q", tc.source, got, tc.want)
		}
	}
	// Adding a local closure or re-saving a loaded closure must not collide with
	// private persisted closure IDs or mutate the still-live original program.
	functionStoreEval(t, other, `$own=function(){return "local";};storeFunction("makerAgain","maker");`)
	if got := functionStoreEval(t, functionStoreSession(t), `$f=makerAgain();return $f("there");`).S; got != "HI THERE" {
		t.Fatal(got)
	}
	if got := functionStoreEval(t, s, `return original(5);`).I; got != 120 {
		t.Fatal("saving changed source function", got)
	}
}

func TestFunctionStoreLocalOverrideAndProgramIsolation(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `function value(){return 1;}storeFunction("value");`)
	other := functionStoreSession(t)
	if _, err := other.Eval(`function value(){return 2;} function broken( {`); err == nil {
		t.Fatal("bad source accepted")
	}
	if got := functionStoreEval(t, other, `return value();`).I; got != 1 {
		t.Fatal("failed definition changed loaded function", got)
	}
	if got := functionStoreEval(t, other, `function value(){return 3;}return value();`).I; got != 3 {
		t.Fatal(got)
	}
	if _, err := other.Eval(`function value(){return 4;}`); err == nil {
		t.Fatal("ordinary local redeclaration unexpectedly accepted")
	}
	program, err := Compile(`return value();`, "cached.php", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int64{1, 2} {
		got, err := Run(program, Options{Stdout: io.Discard})
		if err != nil || got.Value.I != want {
			t.Fatalf("got %+v %v, want %d", got, err, want)
		}
		if len(program.Functions) != 0 {
			t.Fatal("autoload mutated cached program")
		}
		functionStoreEval(t, s, `function value(){return 2;}storeFunction("value");`)
	}
	got, _, err := executeTest(t, `function value(){return 9;}echo value();`)
	if err != nil || got != "9" {
		t.Fatalf("local script override: %q %v", got, err)
	}
}

func TestFunctionStoreNamespacesAndWorkerSnapshot(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `namespace Demo;function original($n){return $n<1?0:1+original($n-1);}storeFunction("Saved\\count","Demo\\original");`)
	other := functionStoreSession(t)
	if got := functionStoreEval(t, other, `return \Saved\count(6);`).I; got != 6 {
		t.Fatal(got)
	}
	functionStoreEval(t, s, `function newer($n){return 99;}storeFunction("Saved\\count","Demo\\newer");`)
	if got := functionStoreEval(t, other, `$t=go_spawn("Saved\\count",3);return go_await($t);`).I; got != 3 {
		t.Fatal("worker reloaded DB instead of inheriting parent definitions", got)
	}
	if got := functionStoreEval(t, functionStoreSession(t), `return \Saved\count(1);`).I; got != 99 {
		t.Fatal(got)
	}
}

func TestFunctionStoreErrorsAndDisabled(t *testing.T) {
	path := functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `function good(){return 1;}storeFunction("good");`)
	for _, source := range []string{`storeFunction();`, `storeFunction(123);`, `storeFunction("");`, `storeFunction("../bad");`, `storeFunction("missing");`, `storeFunction("strlen");`, `storeFunction("good",null);`, `unstoreFunction(array());`} {
		if _, err := s.Eval(source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
	if got := functionStoreEval(t, functionStoreSession(t), `return good();`).I; got != 1 {
		t.Fatal(got)
	}
	err := withFunctionStore(context.Background(), path, false, func(db boltStore) error {
		return db.Update([]boltOperation{{action: "put", bucket: functionBucket, key: "broken", value: "not json"}})
	})
	if err != nil {
		t.Fatal(err)
	}
	broken := NewSession(Options{Stdout: io.Discard})
	defer broken.Close()
	if broken.Err() == nil || !strings.Contains(broken.Err().Error(), "broken") {
		t.Fatal(broken.Err())
	}
	if _, err := broken.Eval(`return 1;`); err == nil {
		t.Fatal("corruption ignored")
	}
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	disabled := functionStoreSession(t)
	if functionStoreEval(t, disabled, `return function_exists("good");`).Truth() {
		t.Fatal("disabled autoload ran")
	}
	if _, err := disabled.Eval(`function good(){return 1;}storeFunction("good");`); err == nil {
		t.Fatal("disabled storage wrote")
	}
}

func TestFunctionStoreConcurrentSessions(t *testing.T) {
	functionStoreTestPath(t)
	var workers sync.WaitGroup
	errors := make(chan error, 12)
	for i := 0; i < 12; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			s := NewSession(Options{Stdout: io.Discard})
			defer s.Close()
			_, err := s.Eval(fmt.Sprintf(`function item%d(){return %d;}storeFunction("item%d");`, i, i, i))
			errors <- err
		}(i)
	}
	workers.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	s := functionStoreSession(t)
	for i := 0; i < 12; i++ {
		if got := functionStoreEval(t, s, fmt.Sprintf(`return item%d();`, i)).I; got != int64(i) {
			t.Fatalf("item%d = %d", i, got)
		}
	}
}
