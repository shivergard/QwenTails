package php

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProcessTimeoutPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "functions.db")
	t.Setenv("GOPHPNIK_FUNCTION_DB", path)
	setting, err := LoadProcessTimeout(context.Background())
	if err != nil || setting.Type != "off" || setting.TimeMs != 0 {
		t.Fatalf("default: %+v %v", setting, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("default created a database")
	}
	var applied []ProcessTimeout
	s := NewSession(Options{Stdout: io.Discard, ProcessTimeout: func(c ProcessTimeout) { applied = append(applied, c) }})
	defer s.Close()
	for _, code := range []string{`timeoutProcess("EXIT",1500);`, `timeoutProcess("sound",250);`, `timeoutProcess("off",0);`} {
		if _, err := s.Eval(code); err != nil {
			t.Fatal(err)
		}
		saved, err := LoadProcessTimeout(context.Background())
		if err != nil || saved != applied[len(applied)-1] {
			t.Fatalf("persisted: %+v %v", saved, err)
		}
	}
	if _, err := s.Eval(`go_await(go_spawn("timeoutProcess","off",0));`); err != nil {
		t.Fatal(err)
	}
	if applied[0].Type != "exit" || applied[0].TimeMs != 1500 || applied[2].TimeMs != 0 {
		t.Fatal(applied)
	}
	// An already pooled default database must not deadlock on its own Bolt lock.
	if _, err = s.Eval(`$db=bolt_open(getenv("GOPHPNIK_FUNCTION_DB")); timeoutProcess("sound",500); bolt_close($db);`); err != nil {
		t.Fatal(err)
	}
	saved, err := LoadProcessTimeout(context.Background())
	if err != nil || saved.TimeMs != 500 {
		t.Fatalf("pooled save: %+v %v", saved, err)
	}
}

func TestProcessTimeoutValidationAndFailedSave(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	called := false
	s := NewSession(Options{Stdout: io.Discard, ProcessTimeout: func(ProcessTimeout) { called = true }})
	defer s.Close()
	for _, source := range []string{`timeoutProcess("exit",-1);`, `timeoutProcess("unknown",50);`, `timeoutProcess(1,50);`, `timeoutProcess("exit","50");`, `timeoutProcess("exit",9223372036854775807);`, `timeoutProcess("exit",100);`} {
		if _, err := s.Eval(source); err == nil {
			t.Fatalf("accepted %s", source)
		}
	}
	if called {
		t.Fatal("failed save applied timeout")
	}
}

func TestProcessTimeoutRejectsCorruptRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	t.Setenv("GOPHPNIK_FUNCTION_DB", path)
	for _, raw := range []string{`{`, `{"version":2,"type":"exit","time_ms":5}`, `{"version":1,"type":"bad","time_ms":5}`, strings.Repeat("x", 1025)} {
		err := withFunctionStore(context.Background(), path, true, func(db boltStore) error {
			return db.Update([]boltOperation{{action: "put", bucket: processSettingsBucket, key: processTimeoutKey, value: raw}})
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = LoadProcessTimeout(context.Background()); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
