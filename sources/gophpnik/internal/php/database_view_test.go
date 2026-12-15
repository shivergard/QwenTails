//go:build !js && !wasip1 && !plan9

package php

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func TestDatabaseViewBinaryNestedAndConflict(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	path := filepath.Join(t.TempDir(), "data.db")
	db, err := bolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = db.Update(func(tx *bolt.Tx) error {
		b, e := tx.CreateBucket([]byte("outer"))
		if e != nil {
			return e
		}
		b, e = b.CreateBucket([]byte("nested"))
		if e != nil {
			return e
		}
		return b.Put([]byte{0, 255}, []byte{0, 255, 1})
	})
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	s := functionStoreSession(t)
	entries, err := s.DatabaseViewList(path, nil)
	if err != nil || len(entries) != 1 || !entries[0].Bucket || entries[0].Key != "outer" {
		t.Fatal(entries, err)
	}
	entries, err = s.DatabaseViewList(path, []string{"outer"})
	if err != nil || len(entries) != 1 || !entries[0].Bucket {
		t.Fatal(entries, err)
	}
	key := string([]byte{0, 255})
	buckets := []string{"outer", "nested"}
	old, err := s.DatabaseViewRead(path, buckets, key)
	if err != nil || !bytes.Equal(old, []byte{0, 255, 1}) {
		t.Fatal(old, err)
	}
	if err = s.DatabaseViewSave(path, buckets, key, old, []byte{4, 5}); err != nil {
		t.Fatal(err)
	}
	if err = s.DatabaseViewSave(path, buckets, key, old, []byte("stale")); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	value, err := s.DatabaseViewRead(path, buckets, key)
	if err != nil || !bytes.Equal(value, []byte{4, 5}) {
		t.Fatal(value, err)
	}
	if err = s.DatabaseViewSave(path, buckets, key, value, []byte{}); err != nil {
		t.Fatal(err)
	}
	if value, err = s.DatabaseViewRead(path, buckets, key); err != nil || len(value) != 0 {
		t.Fatal(value, err)
	}
}

func TestDatabaseViewDefaultsAndPooledHandle(t *testing.T) {
	path := functionStoreTestPath(t)
	s := functionStoreSession(t)
	functionStoreEval(t, s, `function saved(){return 1;} storeFunction("saved");`)
	if got, err := s.DatabaseViewPath(""); err != nil || got != path {
		t.Fatal(got, err)
	}
	// This handle retains the file lock; the viewer must borrow it.
	s.vm.globals.vars["path"] = String(path)
	functionStoreEval(t, s, `$db=bolt_open($path);bolt_put($db,"data","key","before");`)
	value, err := s.DatabaseViewRead(path, []string{"data"}, "key")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.DatabaseViewSave(path, []string{"data"}, "key", value, []byte("after")); err != nil {
		t.Fatal(err)
	}
	if got := functionStoreEval(t, s, `return bolt_get($db,"data","key");`).S; got != "after" {
		t.Fatal(got)
	}
	functionStoreEval(t, s, `bolt_close($db);`)
	if _, err = s.DatabaseViewPath(filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestDatabaseViewerBuiltinIsREPLOnly(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	calls := 0
	s := NewSession(Options{Stdout: io.Discard, BoltDBView: func(path string) error { calls++; return nil }})
	defer s.Close()
	for _, source := range []string{`boltDbView();`, `boltDbView("test.db");`, `boltDbView;`} {
		if _, err := s.Eval(source); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 3 {
		t.Fatal(calls)
	}
	if _, err := s.Eval(`boltDbView(1);`); err == nil {
		t.Fatal("non-string path accepted")
	}
	if _, err := s.Eval(`$task=go_spawn(function(){boltDbView();});go_await($task);`); err == nil || calls != 3 {
		t.Fatal(calls, err)
	}
	p, err := Compile(`boltDbView();`, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Run(p, Options{Stdout: io.Discard}); err == nil || !strings.Contains(err.Error(), "interactive REPL") {
		t.Fatal(err)
	}
}
