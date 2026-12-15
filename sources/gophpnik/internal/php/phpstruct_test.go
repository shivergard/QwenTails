package php

import (
	"bytes"
	"strings"
	"testing"
)

func TestPHPStruct(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"constructor", `struct Person { string $Name; int $Age; function __construct($name,$age=20){$this->Name=$name;$this->Age=$age;} function greet($prefix="Hi "){return $prefix.$this->Name;} function birthday(){return ++$this->Age;} } $p=new Person("Alice"); echo $p->greet(),":",$p->birthday(),":",gettype($p);`, "Hi Alice:21:object"},
		{"defaults", `struct S { int $i; float $f=2; bool $b; string $s="x"; array $a=array(1,-2); mixed $m; } $a=new S; $b=new S(); $a->a[]=3; echo json_encode($b),":",count($a->a);`, `{"i":0,"f":2,"b":false,"s":"x","a":[1,-2],"m":null}:3`},
		{"public", `struct S { public int $n=1; public function add($n){$this->n+=$n; return $this->n;} } $s=new S(); echo $s->ADD(2);`, "3"},
		{"identity", `struct S { int $n; function self(){return $this;} } $a=new S(); $b=$a; $b->n=7; echo $a->n,":",$a===$b,":",$a->self()===$a,":",$a===new S();`, "7:1:1:"},
		{"nested", `struct A { B $child; } struct B { int $n=2; } $a=new A(); $a->child=new B(); $a->child->n++; echo $a->child->n;`, "3"},
		{"hoisted", `$s=new S(); echo $s->value(); struct S { function value(){return 42;} }`, "42"},
		{"namespace", `namespace Demo; struct S { int $n=3; function value(){return helper()+$this->n;} } function helper(){return 4;} namespace Other; $s=new \Demo\S(); echo $s->value();`, "7"},
		{"go_import", `import "go/strings"; struct S { string $name="alice"; function greet(){return strings::ToUpper($this->name);} } $s=new S(); echo $s->greet();`, "ALICE"},
		{"closure", `struct S { int $n=5; function callback(){return function() use($this){return $this->n;};} } $s=new S(); $f=$s->callback(); echo $f();`, "5"},
		{"callbacks", `struct S { int $n=1; function add($x){$this->n+=$x;return $this->n;} } $s=new S(); echo call_user_func(array($s,"add"),2),":",call_user_func_array(array($s,"add"),array(3)),":",$s->n;`, "3:6:6"},
		{"worker_method", `struct S { int $n=1; function add($x){$this->n+=$x;return $this;} } $s=new S(); $task=go_spawn(array($s,"add"),4); $r=go_await($task); echo $s->n,":",$r->n; $r->n=9; echo ":",go_await($task)->n;`, "1:5:5"},
		{"worker_go_method", `import "go/image"; $p=image::Pt(1,2); $t=go_spawn(array($p,"Add"),image::Pt(3,4)); $r=go_await($t); echo $p->X,":",$r->X,":",$r->Y;`, "1:4:6"},
		{"worker_cycles", `struct Node { int $n=1; Node $next; function work($other){$this->n=7;return array($this,$other);} } $s=new Node(); $s->next=$s; $t=go_spawn(array($s,"work"),$s); $r=go_await($t); echo $s->n,":",$r[0]->n,":",$r[0]===$r[1],":",$r[0]->next===$r[0],":",$r[0]!==$s;`, "1:7:1:1:1"},
		{"help", `struct S { int $n; function add($x=1){return $x;} } $s=new S(); echo strpos(help($s,false),'int $n')!==false,":",strpos(help("S",false),"S::add")!==false,":",strpos(help(array($s,"add"),false),'$x')!==false,":",function_exists("S::add");`, "1:1:1:"},
		{"json_cycle", `struct S { mixed $next; } $s=new S(); $s->next=$s; echo json_encode($s)===false;`, "1"},
		{"keyword", `function struct($n){return $n;} echo struct(5);`, "5"},
		{"temporary", `struct S { int $n=3; function self(){return $this;} } $s=new S(); $s->self()->n=7; echo $s->n;`, "7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := executeTest(t, tc.source)
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestPHPStructErrors(t *testing.T) {
	for _, tc := range []struct{ source, message string }{
		{`struct S { int $n; } $s=new S(); $s->n="bad";`, "expected int"},
		{`struct S { int $n="bad"; }`, "expected int"},
		{`struct S { int $n=time(); }`, "defaults must be literals"},
		{`struct S { int $n; int $n; }`, "duplicate field"},
		{`struct S { function f(){} function F(){} }`, "duplicate method"},
		{`struct S {} struct s {}`, "cannot redeclare struct"},
		{`if(true){struct S {}}`, "file top level"},
		{`$s=new Unknown();`, "unknown struct"},
		{`struct S {} $s=new S(1);`, "no constructor"},
		{`struct S {} $s=new S(); $s->missing=1;`, "unknown field"},
		{`struct S {} $s=new S(); $s->missing();`, "unknown method"},
		{`struct S { function f(){} } call_user_func("S::f");`, "requires a struct receiver"},
		{`struct S { function f(){} } go_spawn("S::f");`, "requires a struct receiver"},
		{`struct S {} $s=new S(); go_spawn(array($s,"missing"));`, "unknown method"},
		{`struct S { function f(){$this=1;} }`, "cannot assign to $this"},
		{`struct S { function f($this){} }`, "cannot be a parameter"},
		{`struct S { function f(){global $this;} }`, "cannot use $this"},
		{`struct S { int $n; } $s=new S(); unset($s->n);`, "cannot unset"},
		{`struct A { A $child; } struct B {} $a=new A(); $a->child=new B();`, "expected A"},
		{`struct S { function f(){return $this->f();} } $s=new S(); $s->f();`, "maximum call depth"},
	} {
		_, _, err := executeTest(t, tc.source)
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: %v; expected %s", tc.source, err, tc.message)
		}
	}
}

func TestPHPStructSession(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(Options{Stdout: &out})
	defer s.Close()
	_, err := s.EvalFile(`<?php struct Counter { int $n=1; function add($n){$this->n+=$n;return $this->n;} } $c=new Counter();`, "startup.php")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Eval(`struct Bad { function nope(){ missing::Call(); } }`); err == nil {
		t.Fatal("expected failed declaration")
	}
	for _, source := range []string{`struct Bad { function ok(){return 2;} }`, `$t=go_spawn(array($c,"add"),5);`, `echo $c->add(2),":",go_await($t),":",help("Counter",false)!="";`} {
		if _, err = s.Eval(source); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "3:6:1" {
		t.Fatal(out.String())
	}
}

func TestPHPStructCycleDisplayAndBytecode(t *testing.T) {
	p, err := Compile(`struct S { mixed $next; mixed $other; int $n=4; function f(){return $this->n;} } $s=new S(); $s->next=$s; $s->other=$s; print_r($s); var_dump($s); return $s->f();`, "struct.php", true)
	if err != nil {
		t.Fatal(err)
	}
	data, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	p, err = Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := Run(p, Options{Stdout: &out})
	if err != nil || r.Value.I != 4 || strings.Count(out.String(), "*RECURSION*") != 4 || out.Len() > 4096 {
		t.Fatalf("%v %v", r, err)
	}
}
