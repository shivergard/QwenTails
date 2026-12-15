package php

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func sharedEval(t *testing.T, registry *SharedTasks, source string, max uint64) Result {
	t.Helper()
	p, err := Compile(source, "shared-test.php", true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Run(p, Options{SharedTasks: registry, Stdout: io.Discard, Stderr: io.Discard, MaxSteps: max})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func sharedField(v Value, key string) Value { field, _ := v.A.Get(String(key)); return field }

func awaitShared(t *testing.T, registry *SharedTasks, id string) Value {
	t.Helper()
	registry.mu.Lock()
	task := registry.tasks[id]
	registry.mu.Unlock()
	if task == nil {
		t.Fatalf("missing task %s", id)
	}
	select {
	case <-task.done:
	case <-time.After(5 * time.Second):
		t.Fatal("shared worker did not finish")
	}
	return registry.read(id)
}

func TestSharedTaskOutlivesSession(t *testing.T) {
	registry := NewSharedTasks()
	defer registry.Close()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	const path = "go/shared_task_test"
	RegisterGoPackage(path, "gopkg_sharedcheck.go", map[string]any{
		"Block": func() { close(entered); <-release },
	})
	defer func() { goRegistry.Lock(); delete(goRegistry.packages, path); goRegistry.Unlock() }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out bytes.Buffer
	s := NewSession(Options{SharedTasks: registry, Context: ctx, Stdout: &out})
	defer s.Close()
	r, err := s.Eval(`import "go/shared_task_test" as test;
struct Counter { int $n=3; function work(){
 $this->n++; go_publish(array("counter"=>$this));
 echo "started"; test::Block(); $this->n=20;
 return array("counter"=>$this);
} }
$counter=new Counter(); return go_spawn_shared(array($counter,"work"));`)
	if err != nil {
		t.Fatal(err)
	}
	id := r.Value.S
	if len(id) != 48 {
		t.Fatalf("bad task ID %q", id)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not start")
	}
	cancel()
	s.Close()
	if out.Len() != 0 {
		t.Fatalf("worker wrote into originating session: %q", &out)
	}
	// A different program/session has no Counter definition and reads plain data.
	read := sharedEval(t, registry, fmt.Sprintf(`return go_task_read("%s");`, id), 0).Value
	if sharedField(read, "status").S != "running" || sharedField(read, "output").S != "started" {
		t.Fatalf("unexpected running snapshot: %s", printR(read, 0))
	}
	data := sharedField(read, "data")
	counter := sharedField(data, "counter")
	if sharedField(counter, "n").I != 4 {
		t.Fatal("publication missing")
	}
	counter.A.Set(String("n"), Int(999), false)
	unblock()
	finished := awaitShared(t, registry, id)
	if sharedField(finished, "status").S != "completed" || sharedField(sharedField(sharedField(finished, "result"), "counter"), "n").I != 20 {
		t.Fatal(printR(finished, 0))
	}
	if sharedField(sharedField(sharedField(finished, "data"), "counter"), "n").I != 4 {
		t.Fatal("published snapshot mutated")
	}
	if sharedField(registry.read(id), "output").S != "started" {
		t.Fatal("read consumed output")
	}
	if s.vm.globals.vars["counter"].record.fields["n"].I != 3 {
		t.Fatal("worker mutated caller object")
	}
	other := NewSharedTasks()
	defer other.Close()
	if other.read(id).Truth() {
		t.Fatal("unrelated registry leaked a task")
	}
}

func TestSharedTaskResultsAndErrors(t *testing.T) {
	for _, c := range []struct{ name, source, status, want string }{
		{"builtin", `return go_spawn_shared("strtoupper","ok");`, "completed", "OK"},
		{"closure", `$a=array(42);return go_spawn_shared(function()use($a){return $a[0];});`, "completed", "42"},
		{"go_struct", `import "go/image";return go_spawn_shared(function(){return image::Pt(1,2);});`, "completed", "Array"},
		{"nested", `return go_spawn_shared(function(){return go_await(go_spawn("strlen","abcd"));});`, "completed", "4"},
		{"error", `return go_spawn_shared(function(){echo "before";missing();});`, "failed", "undefined function"},
		{"exit", `return go_spawn_shared(function(){exit(7);});`, "failed", "status 7"},
		{"limit", `return go_spawn_shared(function(){while(true){}});`, "failed", "instruction limit"},
		{"panic", `import "go/strings";return go_spawn_shared(function(){return strings::Repeat("a",-1);});`, "failed", "Go panic"},
		{"result_closure", `return go_spawn_shared(function(){return function(){};});`, "failed", "cannot contain closure"},
		{"publish_task", `return go_spawn_shared(function(){go_publish(go_spawn("strlen","a"));});`, "failed", "cannot contain task"},
		{"cycle", `struct S { S $next; } return go_spawn_shared(function(){$s=new S();$s->next=$s;go_publish($s);});`, "failed", "possible cycle"},
		{"data_limit", `return go_spawn_shared(function(){go_publish(str_repeat("a",1048576));});`, "failed", "storage budget"},
		{"output_limit", `return go_spawn_shared(function(){echo str_repeat("a",1048577);});`, "failed", "output exceeds"},
		{"nested_publish", `return go_spawn_shared(function(){return go_await(go_spawn(function(){go_publish(1);}));});`, "failed", "only available inside"},
	} {
		t.Run(c.name, func(t *testing.T) {
			registry := NewSharedTasks()
			defer registry.Close()
			id := sharedEval(t, registry, c.source, 10000).Value.S
			v := awaitShared(t, registry, id)
			if sharedField(v, "status").S != c.status {
				t.Fatal(printR(v, 0))
			}
			field := "result"
			if c.status == "failed" {
				field = "error"
			}
			if !strings.Contains(sharedField(v, field).Text(), c.want) {
				t.Fatal(printR(v, 0))
			}
		})
	}
	for _, source := range []string{`go_publish(1);`, `go_task_read(3);`, `go_spawn_shared(3);`, `go_spawn_shared("missing");`} {
		if _, _, err := executeTest(t, source); err == nil {
			t.Fatalf("expected error for %s", source)
		}
	}
}

func TestSharedTaskCancellationAndRetention(t *testing.T) {
	r := NewSharedTasks()
	id := sharedEval(t, r, `return go_spawn_shared(function(){while(true){}});`, 0).Value.S
	r.Close()
	r.Close()
	if sharedField(awaitShared(t, r, id), "status").S != "cancelled" {
		t.Fatal("shutdown did not cancel task")
	}
	if _, err := r.add(); err == nil {
		t.Fatal("closed registry accepted task")
	}
	owned := NewSession(Options{Stdout: io.Discard})
	defer owned.Close()
	result, err := owned.Eval(`return go_spawn_shared(function(){while(true){}});`)
	if err != nil {
		t.Fatal(err)
	}
	owned.Close()
	if sharedField(awaitShared(t, owned.vm.sharedTasks, result.Value.S), "status").S != "cancelled" {
		t.Fatal("owned registry survived close")
	}
	r = NewSharedTasks()
	defer r.Close()
	var first *sharedTask
	for i := 0; i < sharedTaskLimit; i++ {
		task, err := r.add()
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = task
		}
	}
	if _, err := r.add(); err == nil {
		t.Fatal("active capacity not enforced")
	}
	first.finished = time.Now()
	if _, err := r.add(); err != nil {
		t.Fatal(err)
	}
	if r.read(first.id).Truth() {
		t.Fatal("oldest completed task not evicted")
	}
	for _, task := range r.tasks {
		task.finished = time.Now().Add(-sharedRetention)
	}
	if r.read("unknown").Truth() || len(r.tasks) != 0 {
		t.Fatal("expired tasks not pruned")
	}
}

func TestSharedTaskConcurrentReads(t *testing.T) {
	r := NewSharedTasks()
	defer r.Close()
	id := sharedEval(t, r, `return go_spawn_shared(function(){for($i=0;$i<2000;$i++){go_publish(array("n"=>$i));echo ".";}return 42;});`, 0).Value.S
	var readers sync.WaitGroup
	for i := 0; i < 8; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for n := 0; n < 200; n++ {
				v := r.read(id)
				if v.Kind != "array" {
					t.Error("missing concurrent task")
					return
				}
				sharedField(v, "data").Clone()
			}
		}()
	}
	v := awaitShared(t, r, id)
	readers.Wait()
	if sharedField(v, "status").S != "completed" || sharedField(v, "result").I != 42 || len(sharedField(v, "output").S) != 2000 {
		t.Fatal(printR(v, 0))
	}
}
