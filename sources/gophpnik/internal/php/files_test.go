package php

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestFileStreaming(t *testing.T) {
	dir := t.TempDir()
	data := "first\r\n\n" + strings.Repeat("x", 128*1024) + "\nlast\x00\xff"
	if err := os.WriteFile(filepath.Join(dir, "data"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, code, want string }{
		{"lines", `$f=fopen("data","rb");$n=0;$s="";while(($line=fgets($f))!==false){$s.=$line;$n++;}echo $n,":",strlen($s),":",feof($f),":",fclose($f);`, "4:131087:1:1"},
		{"chunks", `$f=fopen("data","r");echo json_encode(array(fgets($f,4),fgets($f,4),fgets($f,4),fgets($f,4)));`, `["fir","st\r","\n","\n"]`},
		{"invalid", `echo json_encode(array(fopen("missing","r"),fopen("data","w"),fopen(".","r"),fopen("file://data","r"),fgets(false),feof(false),fclose(false)));`, `[false,false,false,false,false,false,false]`},
		{"length", `$f=fopen("data","r");echo json_encode(array(fgets($f,0),fgets($f,1),fgets($f,-1),feof($f),fgets($f,2)));`, `[false,false,false,false,"f"]`},
		{"aliases", `$f=fopen("data","r");$g=$f;echo json_encode(array($f===$g,$f===$f,$f===fopen("data","r"),gettype($f),fclose($g),fgets($f),fclose($f)));`, `[true,true,false,"resource",true,false,false]`},
		{"worker", `$f=fopen("data","r");$t=go_spawn(function($f){return fgets($f);},$f);echo go_await($t);echo fgets($f);`, "first\r\n\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var out bytes.Buffer
			s := NewSession(Options{Stdout: &out, WorkDir: dir})
			defer s.Close()
			if _, err := s.Eval(c.code); err != nil {
				t.Fatal(err)
			}
			if out.String() != c.want {
				t.Fatalf("got %q want %q", out.String(), c.want)
			}
		})
	}
}

func TestFileEOFCompatibility(t *testing.T) {
	reference := "/tmp/php53-reference/php-5.3.29/sapi/cli/php"
	for _, data := range []string{"", "a", "a\n", "a\r\nb", "\x00\xff\n"} {
		for _, suffix := range []string{"", ",2", ",3"} {
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "data"), []byte(data), 0600)
			code := `$f=fopen("data","rb");$result=array(feof($f));for($i=0;$i<6;$i++){$v=fgets($f` + suffix + `);$result[]=array($v===false?false:base64_encode($v),feof($f));}echo json_encode($result);fclose($f);`
			var out bytes.Buffer
			s := NewSession(Options{Stdout: &out, WorkDir: dir})
			if _, err := s.Eval(code); err != nil {
				t.Fatal(err)
			}
			s.Close()
			if _, err := os.Stat(reference); err == nil {
				cmd := exec.Command(reference, "-r", code)
				cmd.Dir = dir
				want, err := cmd.Output()
				if err != nil {
					t.Fatal(err)
				}
				var actualValue, expectedValue any
				if err := json.Unmarshal(out.Bytes(), &actualValue); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(want, &expectedValue); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(actualValue, expectedValue) {
					t.Fatalf("data %q length %s: got %s want %s", data, suffix, &out, want)
				}
			} else if !strings.Contains(out.String(), "false,true") {
				t.Fatalf("missing EOF: %s", &out)
			}
		}
	}
}

func TestFileLifetime(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "data"), []byte("one\ntwo\n"), 0600)
	s := NewSession(Options{WorkDir: dir})
	r, err := s.Eval(`$f=fopen("data","r");return $f;`)
	if err != nil {
		t.Fatal(err)
	}
	f := r.Value.stream
	r, err = s.Eval(`return fgets($f);`)
	if err != nil || r.Value.S != "one\n" {
		t.Fatalf("%+v %v", r, err)
	}
	// A close in another goroutine must synchronize with reads through aliases.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); f.close() }()
	s.Eval(`fgets($f);`)
	wg.Wait()
	s.Close()
	if !f.closed {
		t.Fatal("file remains open")
	}
	// Even an externally owned shared-task registry must not retain request files.
	registry := NewSharedTasks()
	defer registry.Close()
	p, err := Compile(`return fopen("data","r");`, "test", true)
	if err != nil {
		t.Fatal(err)
	}
	r, err = Run(p, Options{WorkDir: dir, SharedTasks: registry})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Value.stream.closed {
		t.Fatal("request file leaked")
	}
}

func TestFileLargerThan32BitAddressSpace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(5 << 30); err != nil {
		f.Close()
		t.Skipf("sparse file unsupported: %v", err)
	}
	f.WriteAt([]byte("first\n"), 0)
	f.Close()
	s := NewSession(Options{WorkDir: filepath.Dir(path)})
	defer s.Close()
	r, err := s.Eval(`$f=fopen("large","rb");$first=fgets($f);$chunk=fgets($f,65537);return array($first,strlen($chunk),feof($f));`)
	if err != nil {
		t.Fatal(err)
	}
	got := r.Value.A.Entries
	if got[0].Value.S != "first\n" || got[1].Value.I != 65536 || got[2].Value.Truth() {
		t.Fatalf("bad sparse file read: %+v", r)
	}
}
