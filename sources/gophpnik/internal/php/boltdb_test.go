//go:build !js && !wasip1 && !plan9

package php

import (
	"bytes"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestBoltPersistenceAndTransactions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	source := fmt.Sprintf(`$d=bolt_open(%q);bolt_put($d,"users","b","B");bolt_put($d,"users","a","");bolt_put($d,"raw","bytes",chr(0).chr(255));echo bolt_open(%q)===$d,":",json_encode(bolt_keys($d,"users")),":",json_encode(bolt_buckets($d)),":",json_encode(bolt_get($d,"users","a")),":",json_encode(bolt_get($d,"users","missing"));bolt_close($d);bolt_close($d);`, path, path)
	out, _, err := executeTest(t, source)
	if err != nil || out != `1:["a","b"]:["raw","users"]:"":false` {
		t.Fatalf("%q %v", out, err)
	}
	out, _, err = executeTest(t, fmt.Sprintf(`$d=bolt_open(%q);echo base64_encode(bolt_get($d,"raw","bytes")),":",bolt_get($d,"users","b");bolt_delete($d,"users","b");bolt_delete_bucket($d,"raw");echo ":",json_encode(bolt_keys($d,"users","a",1));`, path))
	if err != nil || out != "AP8=:B:[\"a\"]" {
		t.Fatalf("%q %v", out, err)
	}
	r := NewSharedTasks()
	defer r.Close()
	// A backend validation error after the first write must roll back all writes.
	p, err := Compile(fmt.Sprintf(`$d=bolt_open(%q);bolt_batch($d,array(array("op"=>"put","bucket"=>"users","key"=>"rollback","value"=>"bad"),array("op"=>"put","bucket"=>"users","key"=>"","value"=>"invalid")));`, path), "batch.php", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Run(p, Options{SharedTasks: r, Stdout: io.Discard}); err == nil {
		t.Fatal("invalid batch succeeded")
	}
	result := sharedEval(t, r, fmt.Sprintf(`$d=bolt_open(%q);return bolt_get($d,"users","rollback");`, path), 0)
	if result.Value.Kind != "bool" || result.Value.Truth() {
		t.Fatal("partial batch committed")
	}
	sharedEval(t, r, fmt.Sprintf(`$d=bolt_open(%q);bolt_batch($d,array(array("op"=>"create_bucket","bucket"=>"empty"),array("op"=>"put","bucket"=>"users","key"=>"c","value"=>"C"),array("op"=>"delete","bucket"=>"users","key"=>"a")));`, path), 0)
	result = sharedEval(t, r, fmt.Sprintf(`return bolt_get(bolt_open(%q),"users","c");`, path), 0)
	if result.Value.S != "C" {
		t.Fatal(result)
	}
}

func TestBoltConcurrentRequestsAndClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	r := NewSharedTasks()
	defer r.Close()
	var workers sync.WaitGroup
	for i := 0; i < 20; i++ {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			sharedEval(t, r, fmt.Sprintf(`$d=bolt_open(%q);bolt_put($d,"keys",%q,%q);`, path, fmt.Sprint(i), fmt.Sprint(i)), 0)
		}(i)
	}
	workers.Wait()
	result := sharedEval(t, r, fmt.Sprintf(`$d=bolt_open(%q);return count(bolt_keys($d,"keys"));`, path), 0)
	if result.Value.I != 20 {
		t.Fatal(result)
	}
	// Borrowed handles share lifetime; a new open after close gets a fresh handle.
	var out bytes.Buffer
	s := NewSession(Options{SharedTasks: r, Stdout: &out})
	defer s.Close()
	_, err := s.Eval(fmt.Sprintf(`$a=bolt_open(%q);$b=bolt_open(%q);bolt_close($a);bolt_get($b,"keys","0");`, path, path))
	if err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatal(err)
	}
	_, err = s.Eval(fmt.Sprintf(`$c=bolt_open(%q);echo $c!==$a,":",bolt_get($c,"keys","0");`, path))
	if err != nil || out.String() != "1:0" {
		t.Fatalf("%q %v", &out, err)
	}
	r.Close()
	// Shutdown released the OS file lock; a separate registry can open the file.
	if _, _, err = executeTest(t, fmt.Sprintf(`$d=bolt_open(%q);echo bolt_get($d,"keys","0");`, path)); err != nil {
		t.Fatal(err)
	}
}

func TestBoltDiagnostics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "errors.db")
	for _, source := range []string{`bolt_get(1,"b","k");`, `bolt_open(1);`, `bolt_put($d,"b","k",array());`, `bolt_put($d,"","k","v");`, `bolt_keys($d,"b","",0);`, `bolt_batch($d,array(array("op"=>"bad","bucket"=>"b")));`, `bolt_batch($d,array(array("op"=>"put","bucket"=>"b","key"=>"k")));`} {
		_, _, err := executeTest(t, fmt.Sprintf(`$d=bolt_open(%q);`, path)+source)
		if err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}
