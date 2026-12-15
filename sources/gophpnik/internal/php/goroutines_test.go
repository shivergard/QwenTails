package php

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func TestGoroutines(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"closure", `$task=go_spawn(function($x){return $x*2;},21); echo go_await($task);`, "42"},
		{"named", `function work($x,$n=2){return $x*$n;} echo go_await(go_spawn("WORK",21));`, "42"},
		{"builtin", `echo go_await(go_spawn("strtoupper","hello"));`, "HELLO"},
		{"namespace", `namespace Demo; function work(){return 42;} echo go_await(go_spawn("Demo\\work"));`, "42"},
		{"output_once", `$t=go_spawn(function(){echo "child:"; return 42;}); echo "parent:",go_await($t),":",go_await($t);`, "parent:child:42:42"},
		{"isolation", `$x=array(array(1)); define("X",4); $t=go_spawn(function($arg)use($x){global $g; $g=9; $x[0][0]=7; $arg[0][0]=8; define("CHILD",3); return array($x,$arg,X);},$x); $x[0][0]=2; $g=5; echo json_encode(go_await($t)),":",json_encode($x),":",$g,":",defined("CHILD");`, "[[[7]],[[8]],4]:[[2]]:5:"},
		{"global_snapshot", `$n=10; $t=go_spawn(function(){global $n; $n++; return $n;}); $n=30; echo go_await($t),":",$n;`, "11:30"},
		{"nested", `$t=go_spawn(function(){return go_await(go_spawn(function(){echo "nested:";return 42;}));}); echo go_await($t);`, "nested:42"},
		{"go_import", `import "go/strings"; $t=go_spawn(function($s){return strings::ToUpper($s);},"go"); echo go_await($t);`, "GO"},
		{"copied_result", `$t=go_spawn(function(){return array(array(1));}); $a=go_await($t); $a[0][0]=2; echo json_encode(go_await($t));`, "[[1]]"},
		{"closure_result", `$t=go_spawn(function(){ $x=array(21); return function()use($x){$x[0]*=2;return $x[0];};}); $f=go_await($t); echo $f(),":",$f();`, "42:42"},
		{"handle_identity", `$a=go_spawn("strlen","a");$b=go_spawn("strlen","b");echo $a===$a,":",$a===$b,":",$a==$b,":",gettype($a);go_await($a);go_await($b);`, "1:::object"},
		{"handle_argument", `$a=go_spawn(function(){return 42;});$b=go_spawn(function($task){return go_await($task);},$a);echo go_await($b);`, "42"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := executeTest(t, c.source)
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestGoroutineErrors(t *testing.T) {
	for _, c := range []struct{ source, want string }{
		{`go_spawn(12);`, "function name or closure"},
		{`go_spawn("missing");`, "undefined function"},
		{`go_spawn("boolval");`, "undefined function"},
		{`go_await(12);`, "expected a task"},
		{`go_await(go_spawn(function(){missing();}));`, "undefined function missing"},
		{`go_await(go_spawn(function($required){return 1;}));`, "missing argument"},
		{`go_await(go_spawn(function(){exit(7);}));`, "goroutine exited with status 7"},
		{`go_await(go_spawn(function(){while(true){}}));`, "instruction limit"},
		{`import "go/strings";go_await(go_spawn(function(){strings::Repeat("x",-1);}));`, "Go panic"},
	} {
		_, _, err := executeTest(t, c.source)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v; want %s", c.source, err, c.want)
		}
	}
}

func TestGoroutinesOverlap(t *testing.T) {
	// Each worker must enter a blocking Go adapter before either is released.
	// This proves concurrent execution without timing-based speed assertions.
	entered, release := make(chan struct{}, 2), make(chan struct{})
	path := "go/goroutine_test"
	RegisterGoPackage(path, "gopkg_goroutinecheck.go", map[string]any{
		"Block": func() int { entered <- struct{}{}; <-release; return 21 },
	})
	defer func() { goRegistry.Lock(); delete(goRegistry.packages, path); goRegistry.Unlock() }()
	p, err := Compile(`import "go/goroutine_test" as test; $a=go_spawn(function(){return test::Block();}); $b=go_spawn(function(){return test::Block();}); echo go_await($a)+go_await($b);`, "overlap.php", true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { _, err := Run(p, Options{Context: ctx, Stdout: &out}); done <- err }()
	for i := 0; i < 2; i++ {
		select {
		case <-entered:
		case <-ctx.Done():
			close(release)
			<-done
			t.Fatal("workers did not overlap")
		}
	}
	close(release)
	if err := <-done; err != nil || out.String() != "42" {
		t.Fatalf("got %q, %v", &out, err)
	}
}

func TestGoroutineSessionAndCancellation(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(Options{Stdout: &out})
	defer s.Close()
	for _, source := range []string{
		`$task=go_spawn(function($x){return $x*2;},21);`,
		`function later(){return 3;} $other=function(){return 4;};`,
		`echo go_await($task),":",later(),":",$other();`,
	} {
		if _, err := s.Eval(source); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "42:3:4" {
		t.Fatal(out.String())
	}
	if _, err := s.Eval(`$forever=go_spawn(function(){while(true){}});`); err != nil {
		t.Fatal(err)
	}
	task := s.vm.globals.vars["forever"].task
	s.Close()
	select {
	case <-task.done:
		if task.err == nil || !strings.Contains(task.err.Error(), "canceled") {
			t.Fatal(task.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("closing session did not cancel task")
	}
	if _, err := s.Eval(`go_spawn("strlen","x");`); err == nil {
		t.Fatal("closed session accepted work")
	}
}

func TestGoroutineRunLifetime(t *testing.T) {
	p, err := Compile(`return go_spawn(function(){while(true){}});`, "lifetime.php", true)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Run(p, Options{Stdout: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-result.Value.task.done:
		if result.Value.task.err == nil {
			t.Fatal("unawaited task was not cancelled")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("task outlived Run")
	}
}

func TestGoroutineAwaitCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	vm := newVM(&Program{}, Options{Context: ctx})
	defer vm.cancel()
	cancel()
	_, err := vm.await(Value{Kind: "task", task: &goTask{done: make(chan struct{})}})
	if err != context.Canceled {
		t.Fatalf("got %v", err)
	}
}

func TestGoroutineHTTPIsolation(t *testing.T) {
	p, err := Compile(`header("X-Test: parent"); $t=go_spawn(function(){header("X-Test: child");http_response_code(201);echo file_get_contents("php://input");return headers_list();}); echo json_encode(go_await($t));`, "web.php", true)
	if err != nil {
		t.Fatal(err)
	}
	response := NewHTTPResponse()
	var out bytes.Buffer
	_, err = Run(p, Options{Stdout: &out, Response: response, Input: "body:"})
	if err != nil || out.String() != `body:["X-Test: child"]` || response.Status != 200 || fmt.Sprint(response.Headers["X-Test"]) != "[parent]" {
		t.Fatalf("%v output %q response %+v", err, &out, response)
	}
}
