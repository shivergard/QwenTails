//go:build !js && !wasip1 && !plan9

package php

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoredFunctionEditPersistsAndPreservesSession(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `$count=7; function hello($x=2){ /* keep comment */ return $count+$x;} function other(){return 9;} storeFunction("hello");`)
	source, err := s.StoredFunctionSource("HELLO", nil)
	if err != nil || !strings.Contains(source, "/* keep comment */") || strings.Contains(source, "function other") {
		t.Fatalf("source=%q error=%v", source, err)
	}
	other := functionStoreSession(t)
	functionStoreEval(t, other, `$count=7;`)
	functionStoreEval(t, s, `$gate=go_channel(); $worker=go_spawn(function()use($gate){go_channel_receive($gate);return hello();});`)
	edited := strings.Replace(source, "$count+$x", "$count*$x", 1)
	if _, err := s.SaveStoredFunction("hello", edited); err != nil {
		t.Fatal(err)
	}
	if got := functionStoreEval(t, s, `return hello()+other();`).I; got != 23 {
		t.Fatal(got)
	}
	if got := functionStoreEval(t, other, `return hello();`).I; got != 9 {
		t.Fatal("changed another session", got)
	}
	if got := functionStoreEval(t, s, `go_channel_send($gate,1);return go_await($worker);`).I; got != 9 {
		t.Fatal("changed worker snapshot", got)
	}
	fresh := functionStoreSession(t)
	if got := functionStoreEval(t, fresh, `$count=3;return hello();`).I; got != 6 {
		t.Fatal("not persisted", got)
	}
	if got, err := fresh.StoredFunctionSource("hello", nil); err != nil || !strings.Contains(got, "$count*$x") {
		t.Fatal(got, err)
	}
}

func TestStoredFunctionEditRejectsInvalidSourceAndDatabaseFailure(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `function f(){return 1;}storeFunction("f");`)
	for _, source := range []string{
		`function f( {`, `function renamed(){return 2;}`,
		`function f(){return 2;} $sideEffect=1;`, `function f(){return 2;} function g(){}`,
		`function f(){function nested(){} return 2;}`,
	} {
		if _, err := s.SaveStoredFunction("f", source); err == nil {
			t.Fatalf("accepted %s", source)
		}
		if got := functionStoreEval(t, s, `return f();`).I; got != 1 {
			t.Fatal("live definition changed", got)
		}
		if got := functionStoreEval(t, functionStoreSession(t), `return f();`).I; got != 1 {
			t.Fatal("stored definition changed", got)
		}
	}
	// An invalid database path must never install the candidate function.
	s.vm.functionDB = filepath.Join(t.TempDir(), "not-directory", "functions.db")
	if err := os.WriteFile(filepath.Dir(s.vm.functionDB), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveStoredFunction("f", `function f(){return 2;}`); err == nil {
		t.Fatal("accepted database failure")
	}
	if got := functionStoreEval(t, s, `return f();`).I; got != 1 {
		t.Fatal(got)
	}
}

func TestStoredFunctionEditNamespacedAliasAndClosures(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `namespace Demo; import "go/strings" as text; function original($n=2){if($n>0){return original($n-1);} return function(){return text::ToUpper("ok");};} storeFunction("Saved\\alias", "Demo\\original");`)
	source, err := s.StoredFunctionSource(`Saved\alias`, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(source, `function \Saved\alias`) || !strings.Contains(source, `return \Saved\alias($n-1)`) {
		t.Fatal(source)
	}
	if _, err := s.SaveStoredFunction(`Saved\alias`, strings.Replace(source, `"ok"`, `"new"`, 1)); err != nil {
		t.Fatal(err)
	}
	for _, session := range []*Session{s, functionStoreSession(t)} {
		if got := functionStoreEval(t, session, `$f=\Saved\alias(); return $f();`).S; got != "NEW" {
			t.Fatal(got)
		}
	}
}

func TestStoredFunctionLegacyHistoryRecoveryDoesNotExecute(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `function original($n=2){return $n+1;}storeFunction("saved", "original");`)
	record, err := s.storedFunction("saved")
	if err != nil {
		t.Fatal(err)
	}
	record.Function.Source = ""
	data, _ := json.Marshal(record)
	if err := withFunctionStore(s.vm.ctx, s.vm.functionDB, false, func(db boltStore) error {
		return db.Update([]boltOperation{{action: "put", bucket: functionBucket, key: "saved", value: string(data)}})
	}); err != nil {
		t.Fatal(err)
	}
	s = functionStoreSession(t)
	if _, err := s.StoredFunctionSource("saved", nil); err == nil {
		t.Fatal("invented missing source")
	}
	history := []string{`function original($n=2){`, `return $n+1;`, `} echo no_such_function();`, `function original($n=2){return 999;}`}
	source, err := s.StoredFunctionSource("saved", history)
	if err != nil || !strings.Contains(source, `function \saved`) || !strings.Contains(source, `$n+1`) {
		t.Fatal(source, err)
	}
	if _, err := s.SaveStoredFunction("saved", source); err != nil {
		t.Fatal(err)
	}
	if got := functionStoreEval(t, s, `return saved();`).I; got != 3 {
		t.Fatal(got)
	}
	if _, err := functionStoreSession(t).StoredFunctionSource("saved", nil); err != nil {
		t.Fatal("source not migrated", err)
	}
}

func TestStoredFunctionLegacyImportsAcrossHistoryEntries(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `namespace Demo; import "go/strings" as text; function old(){return text::ToUpper("ok");} storeFunction("Demo\\old");`)
	record, err := s.storedFunction(`Demo\old`)
	if err != nil {
		t.Fatal(err)
	}
	record.Function.Source = ""
	data, _ := json.Marshal(record)
	if err := withFunctionStore(s.vm.ctx, s.vm.functionDB, false, func(db boltStore) error {
		return db.Update([]boltOperation{{action: "put", bucket: functionBucket, key: `demo\old`, value: string(data)}})
	}); err != nil {
		t.Fatal(err)
	}
	s = functionStoreSession(t)
	history := []string{`namespace Demo;`, `import "go/strings" as text;`, `import "go/strings" as text;`, `function old(){return text::ToUpper("ok");}`}
	source, err := s.StoredFunctionSource(`Demo\old`, history)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveStoredFunction(`Demo\old`, source); err != nil {
		t.Fatal(err)
	}
	if got := functionStoreEval(t, s, `return \Demo\old();`).S; got != "OK" {
		t.Fatal(got)
	}
}

func TestStoredFunctionAliasKeepsConstructorName(t *testing.T) {
	functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `struct original { public $value=5; } function original(){return new original();} storeFunction("copy", "original");`)
	source, err := s.StoredFunctionSource("copy", nil)
	if err != nil || !strings.Contains(source, "new original()") {
		t.Fatal(source, err)
	}
	if _, err := s.SaveStoredFunction("copy", source); err != nil {
		t.Fatal(err)
	}
	if got := functionStoreEval(t, s, `$v=copy();return $v->value;`).I; got != 5 {
		t.Fatal(got)
	}
}
