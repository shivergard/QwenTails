package php

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestSessionState(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(Options{Stdout: &out, MaxSteps: 10000})
	entries := []string{
		`$x=4; echo "once:"; define("ANSWER",42); import "go/strings";`,
		`function f($a){return strings::ToUpper($a);}`,
		`$closure=function() use($x){return $x;};`,
		`$x++; echo $x,":",f("hi"),":",ANSWER,":",$closure();`,
	}
	for _, entry := range entries {
		if _, err := s.Eval(entry); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "once:5:HI:42:4" {
		t.Fatal(out.String())
	}
	if _, err := s.Eval(`function f(){return 0;}`); err == nil {
		t.Fatal("redefinition accepted")
	}
	if _, err := s.Eval(`import "go/math"; function bad(){missing::X();}`); err == nil {
		t.Fatal("bad compile accepted")
	}
	// The failed compile must not leave its import or function behind.
	if _, err := s.Eval(`import "go/math"; echo math::Sqrt(9);`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Eval(`$x=6; missing();`); err == nil {
		t.Fatal("missing call accepted")
	}
	if _, err := s.Eval(`echo $x,":",f("ok");`); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "36:OK") {
		t.Fatal(out.String())
	}
	result, err := s.Eval(`exit(7);`)
	if err != nil || !result.Exited || result.ExitCode != 7 {
		t.Fatalf("exit: %+v %v", result, err)
	}
}
func TestSessionNamespaceAndClosures(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(Options{Stdout: &out})
	for _, entry := range []string{`namespace Demo; import "go/strings" as str;`, `function f(){return str::ToUpper("ok");} $a=function(){return 1;};`, `$b=function(){return 2;}; echo f(),$a(),$b();`} {
		if _, err := s.Eval(entry); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "OK12" {
		t.Fatal(out.String())
	}
}
func TestInputComplete(t *testing.T) {
	for _, entry := range []string{`$x=1;`, `function f(){return 1;}`, `echo "[;{}]";`, `/*done*/`, `echo );`} {
		if !InputComplete(entry) {
			t.Errorf("complete: %q", entry)
		}
	}
	for _, entry := range []string{`$x=`, `echo "unfinished`, `/*unfinished`, `function f(){`, `if(true)`, `do {echo 1;}`} {
		if InputComplete(entry) {
			t.Errorf("incomplete: %q", entry)
		}
	}
}
func TestHTTPBuiltins(t *testing.T) {
	p, err := Compile(`header("Content-Type: application/json"); header("X-Item: a"); header("X-Item: b",false); header("Location: /next"); header_remove("Location"); http_response_code(201); setcookie("test","a b",0,"/","",true,true); echo PHP_SAPI,":",php_sapi_name(),":",file_get_contents("php://input");`, "web.php", true)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	response := NewHTTPResponse()
	_, err = Run(p, Options{Stdout: &out, Response: response, Input: "raw"})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != 201 || len(response.Headers["X-Item"]) != 2 || response.Headers["Content-Type"][0] != "application/json" {
		t.Fatalf("headers: %+v", response)
	}
	if out.String() != "cli-server:cli-server:raw" {
		t.Fatal(out.String())
	}
	if got := response.Headers["Set-Cookie"][0]; !strings.Contains(got, "test=a+b") || !strings.Contains(got, "HttpOnly") {
		t.Fatal(got)
	}
	for _, line := range []string{"Bad Name: x", "X: a\r\nb", "X: a\x00b"} {
		if err := response.header(line, true, 0); err == nil {
			t.Errorf("accepted %q", line)
		}
	}
}

// Cancel a blocked foreground await, then prove its worker, globals, functions,
// imports and channels remain usable by the very next evaluation.
func TestSessionForegroundCancellation(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", "off")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := NewSession(Options{Stdout: cancelWriter{cancel}, MaxCallDepth: -1})
	defer s.Close()
	_, err := s.EvalContext(ctx, `import "go/strings"; $n=41; function answer(){return $n+1;}
$c=go_channel(); $task=go_spawn(function($c){return go_channel_receive($c)["value"];},$c);
echo "ready"; go_await($task);`)
	if err == nil || !strings.Contains(err.Error(), "canceled") {
		t.Fatalf("expected interruption, got %v", err)
	}
	result, err := s.Eval(`go_channel_send($c,answer(),1000); return strings::ToUpper("ok").go_await($task);`)
	if err != nil || result.Value.Text() != "OK42" {
		t.Fatalf("recovery: %+v %v", result, err)
	}
	// The worker must also outlive a normally completed command.
	if _, err := s.Eval(`$task=go_spawn(function($c){return go_channel_receive($c)["value"];},$c);`); err != nil {
		t.Fatal(err)
	}
	result, err = s.Eval(`go_channel_send($c,99,1000); return go_await($task);`)
	if err != nil || result.Value.Text() != "99" {
		t.Fatalf("background lifetime: %+v %v", result, err)
	}
}

type cancelWriter struct{ cancel context.CancelFunc }

func (w cancelWriter) Write(p []byte) (int, error) { w.cancel(); return len(p), nil }
