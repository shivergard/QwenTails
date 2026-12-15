package php

import (
	"io"
	"strings"
	"testing"
)

func TestSessionInspectVariables(t *testing.T) {
	s := NewSession(Options{Stdout: io.Discard})
	defer s.Close()
	_, err := s.Eval(`
$zeta=array("key"=>42); $alpha=null; $flag=false; $text="hello";
$callback=function($n){return $n;};
struct Node { $next=null; }
$node=new Node(); $node->next=$node;
function local_only(){$hidden=9;} local_only();
switch(2){case 2:break;}
`)
	if err != nil {
		t.Fatal(err)
	}
	text := s.InspectVariables()
	for _, want := range []string{"$alpha = NULL", "$flag = bool(false)", `$text = string(5) "hello"`, "$zeta = array(1)", "int(42)", "$callback = object(Closure)", "$node = object(Node)", "*RECURSION*", "$_SERVER = array(", "$argc = int(0)"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	if strings.Contains(text, "\x00") || strings.Contains(text, "$hidden") || strings.Index(text, "$alpha =") > strings.Index(text, "$zeta =") {
		t.Fatalf("unexpected variable listing: %s", text)
	}
	if next := s.InspectVariables(); next != text {
		t.Fatal("inspection changed session state")
	}
	result, err := s.Eval(`return $zeta["key"] + $callback(1);`)
	if err != nil || result.Value.I != 43 {
		t.Fatalf("inspection affected execution: %+v %v", result, err)
	}
}
