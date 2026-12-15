package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestREPLConfigLoad(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".gophpnik.json")
	if c, err := readREPLConfig(path, home); c != nil || err != nil {
		t.Fatalf("missing config: %v %v", c, err)
	}
	if err := os.WriteFile(path, []byte(`{"repl":{"save_directory":"~/exports","save_filename":"session-{date}_{time}-{timestamp}.php","auto_save":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := readREPLConfig(path, home)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 27, 15, 4, 5, 123456789, time.FixedZone("local", 3600))
	want := filepath.Join(home, "exports", "session-2026-11-27_15-04-05-2026-11-27_15-04-05.123456789.php")
	if !c.AutoSave || c.pathAt(now) != want {
		t.Fatalf("%+v => %q", c, c.pathAt(now))
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	loaded, err := loadREPLConfig()
	if err != nil || loaded == nil || loaded.Directory != c.Directory {
		t.Fatalf("home loading: %+v %v", loaded, err)
	}
	for _, source := range []string{`{`, `{"repl":{"unknown":true}}`, `{"repl":{"auto_save":"yes"}}`, `{"repl":{"save_filename":"../bad.php"}}`, `{"repl":{"save_filename":"{unknown}.php"}}`, `{"repl":{"save_filename":".."}}`, `{"repl":{}} {}`} {
		os.WriteFile(path, []byte(source), 0600)
		if _, err := readREPLConfig(path, home); err == nil {
			t.Errorf("accepted invalid config %s", source)
		}
	}
	os.WriteFile(path, []byte(`{"repl":{}}`), 0600)
	c, err = readREPLConfig(path, home)
	if err != nil || c.Directory != filepath.Join(home, "GoPHPnik", "repl") || c.Filename != "repl-{timestamp}.php" || c.AutoSave {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	os.WriteFile(path, []byte(`{"repl":{"save_directory":"relative"}}`), 0600)
	c, err = readREPLConfig(path, home)
	if err != nil || c.Directory != filepath.Join(home, "relative") {
		t.Fatalf("relative directory: %+v %v", c, err)
	}
}

func TestREPLConfiguredExport(t *testing.T) {
	for _, mode := range []string{"prompt", "automatic", "cancel", "eof", "collision"} {
		t.Run(mode, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "new exports")
			c := &replSaveConfig{Directory: dir, Filename: "session.php", AutoSave: mode == "automatic" || mode == "collision"}
			input := "$n=7;\necho $nX\x0f"
			switch mode {
			case "prompt":
				input += "\n"
			case "cancel":
				input += ":cancel\n"
			case "eof":
			default:
			}
			if mode != "eof" {
				input += "\x7f;\n:quit\n"
			}
			path := filepath.Join(dir, "session.php")
			if mode == "collision" {
				os.MkdirAll(dir, 0700)
				os.WriteFile(path, []byte("original"), 0600)
			}
			var out, errOut bytes.Buffer
			code := replWithConfig(context.Background(), strings.NewReader(input), &out, &errOut, true, true, nil, "", c)
			if code != 0 {
				t.Fatal(code)
			}
			content, err := os.ReadFile(path)
			switch mode {
			case "cancel", "eof":
				if !os.IsNotExist(err) {
					t.Fatalf("cancel created file: %q %v", content, err)
				}
			case "collision":
				if err != nil || string(content) != "original" || !strings.Contains(errOut.String(), "file exists") {
					t.Fatalf("overwrote file: %q %v %s", content, err, &errOut)
				}
			default:
				if err != nil || string(content) != "<?php\n$n=7;\necho $nX\n" {
					t.Fatalf("partial export: %q %v", content, err)
				}
			}
			if mode != "eof" && !strings.Contains(out.String(), "7\nphp >") {
				t.Fatalf("cursor/input not restored: %s", &out)
			}
			if mode == "automatic" && strings.Contains(out.String(), "Save PHP as") {
				t.Fatal("automatic save prompted")
			}
		})
	}
}

func TestREPLConfiguredExplicitSave(t *testing.T) {
	dir := t.TempDir()
	explicit := filepath.Join(dir, "explicit.php")
	config := &replSaveConfig{Directory: filepath.Join(dir, "default"), Filename: "default.php", AutoSave: true}
	var out, errOut bytes.Buffer
	input := "$x=1;\n:save " + explicit + "\n:quit\n"
	code := replWithConfig(context.Background(), strings.NewReader(input), &out, &errOut, false, false, nil, "", config)
	data, err := os.ReadFile(explicit)
	if code != 0 || err != nil || string(data) != "<?php\n$x=1;\n" || errOut.Len() != 0 {
		t.Fatalf("%d %q %v %s", code, data, err, &errOut)
	}
	if _, err := os.Stat(config.Directory); !os.IsNotExist(err) {
		t.Fatal("explicit save created default directory")
	}
}
