package php

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

type structFixture struct {
	Count    int
	Names    []string
	Values   map[string]int
	Children []structChild
}
type structChild struct{ N int }

func (s *structFixture) Add(n int) int       { s.Count += n; return s.Count }
func (s structFixture) Total() int           { return s.Count }
func (s *structFixture) Fail()               { panic("fixture panic") }
func (s structFixture) Unsupported(f func()) { f() }

func init() {
	RegisterGoPackage("go/structfixture", "gopkg_structfixture.go", map[string]any{
		"Record": reflect.TypeOf(structFixture{}),
		"Bump":   func(s *structFixture) { s.Count++ },
	})
}

func TestGoStruct(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"zero", `import "go/image"; $p=image::Point(); echo $p->X,":",$p->Y,":",gettype($p);`, "0:0:object"},
		{"fields", `import "go/image"; $p=image::Point(array("X"=>3,"Y"=>4)); $p->X+=5; ++$p->Y; echo $p->X,":",$p->Y++; echo ":",$p->Y;`, "8:5:6"},
		{"methods", `import "go/image"; $p=image::Pt(2,3); $q=$p->Add(image::Pt(4,5)); echo $q->X,":",$q->Y,":",$p->X,":",$q->String();`, "6:8:2:(6,8)"},
		{"nested", `import "go/image"; $r=image::Rectangle(array("Min"=>array("X"=>1,"Y"=>2),"Max"=>image::Pt(10,20))); $r->Min->X=3; echo $r->Dx(),":",$r->Dy(),":",$r->Min->X;`, "7:18:3"},
		{"identity", `import "go/image"; $p=image::Pt(1,2); $q=$p; $q->X=9; echo $p->X,":",$p===$q,":",$p===image::Pt(9,2);`, "9:1:"},
		{"view", `import "go/image"; $r=image::Rect(1,2,3,4); $p=$r->Min; $p->X=0; echo $r->Min->X,":",$p===$r->Min;`, "0:1"},
		{"array", `import "go/image"; $a=array(image::Pt(1,2)); $a[0]->X=7; echo $a[0]->X;`, "7"},
		{"pointer_method", `import "go/structfixture" as f; $s=f::Record(array("Count"=>1)); echo $s->Add(4),":",$s->Total(); f::Bump($s); echo ":",$s->Count;`, "5:5:6"},
		{"collections", `import "go/structfixture" as f; $s=f::Record(array("Names"=>array("a"),"Values"=>array("x"=>1),"Children"=>array(array("N"=>2)))); $s->Names[]="b"; $s->Values["x"]+=2; $s->Children[0]->N++; echo implode(",",$s->Names),":",$s->Values["x"],":",$s->Children[0]->N;`, "a,b:3:3"},
		{"json", `import "go/image"; echo json_encode(image::Pt(1,2));`, `{"X":1,"Y":2}`},
		{"help", `import "go/image"; $p=image::Point(); echo strpos(help($p,false),"X int")!==false,":",strpos(help("go/image::Point",false),"Add func")!==false;`, "1:1"},
		{"goroutine", `import "go/image"; $p=image::Pt(1,2); $t=go_spawn(function($x){$x->X=20; return $x;},$p); $q=go_await($t); $q->X=30; echo $p->X,":",$q->X,":",go_await($t)->X;`, "1:30:20"},
		{"goroutine_collections", `import "go/structfixture" as f; $s=f::Record(array("Names"=>array("a"),"Values"=>array("x"=>1))); $t=go_spawn(function($v){$v->Names[0]="b"; $v->Values["x"]=7; $v->Add(8); return $v;},$s); $r=go_await($t); echo $s->Names[0],$s->Values["x"],$s->Count,":",$r->Names[0],$r->Values["x"],$r->Count;`, "a10:b78"},
		{"interface", `import "go/image"; import "go/encoding/json"; $r=json::Marshal(image::Pt(2,3)); echo $r[0];`, `{"X":2,"Y":3}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := executeTest(t, tc.source)
			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestGoStructErrors(t *testing.T) {
	for _, tc := range []struct{ source, message string }{
		{`import "go/image"; $p=image::Point(array("Missing"=>1));`, "unknown or unexported field"},
		{`import "go/image"; $p=image::Point(array("X"=>"bad"));`, "field X"},
		{`import "go/image"; $p=image::Point(array(1));`, "string names"},
		{`import "go/image"; image::Point(1,2);`, "zero arguments or one field array"},
		{`import "go/image"; image::Point(1);`, "cannot convert"},
		{`import "go/image"; $p=image::Point(); $p->x=1;`, "unknown or unexported field"},
		{`import "go/image"; $p=image::Point(); echo $p->Missing;`, "unknown or unexported field"},
		{`import "go/image"; $p=image::Point(); $p->X="x";`, "cannot convert"},
		{`import "go/image"; $p=image::Point(); $p->Add(image::Rectangle());`, "cannot convert"},
		{`import "go/image"; $p=image::Point(); $p->Add();`, "expected 1 arguments"},
		{`import "go/image"; $p=image::Point(); $p->Missing();`, "unknown or unexported method"},
		{`import "go/image"; $p=image::Point(); $p->Div(0);`, "Go panic"},
		{`$x=1; echo $x->X;`, "requires a Go struct"},
		{`import "go/image"; $p=image::Point(); unset($p->X);`, "cannot unset"},
		{`import "go/structfixture" as f; $s=f::Record(); $s->Unsupported();`, "unsupported signature"},
		{`import "go/structfixture" as f; $s=f::Record(); $s->Fail();`, "fixture panic"},
	} {
		_, _, err := executeTest(t, tc.source)
		if err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: %v; expected %s", tc.source, err, tc.message)
		}
	}
}

func TestGoStructSnapshotsAndLimits(t *testing.T) {
	input := structFixture{Count: 1, Names: []string{"a"}, Values: map[string]int{"x": 1}}
	v, err := fromGo(reflect.ValueOf(&input), 0)
	if err != nil {
		t.Fatal(err)
	}
	input.Names[0] = "changed"
	input.Values["x"] = 99
	copy, err := toGo(v, reflect.TypeOf(input), 0)
	if err != nil {
		t.Fatal(err)
	}
	got := copy.Interface().(structFixture)
	if got.Names[0] != "a" || got.Values["x"] != 1 {
		t.Fatal(got)
	}
	got.Names[0] = "again"
	names, _ := readGoField(v, "Names")
	if names.A.Entries[0].Value.S != "a" {
		t.Fatal("Go value argument shared backing storage")
	}
	type private struct{ hidden int }
	type resource struct{ P *int }
	type recursive struct{ Next []recursive }
	for _, sample := range []any{private{}, resource{}, recursive{}, struct{ F func() }{}, struct{ Any any }{}} {
		if goDataType(reflect.TypeOf(sample), 0) {
			t.Errorf("accepted unsafe schema %T", sample)
		}
		if _, err := fromGo(reflect.ValueOf(sample), 0); err == nil {
			t.Errorf("accepted unsafe value %T", sample)
		}
	}
}

func TestGoStructSessionAndBytecode(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(Options{Stdout: &out})
	defer s.Close()
	for _, code := range []string{`import "go/image"; $p=image::Pt(1,2);`, `$p->X=7;`, `echo $p->X,":",$p->Add(image::Pt(1,1))->X;`} {
		if _, err := s.Eval(code); err != nil {
			t.Fatal(err)
		}
	}
	if out.String() != "7:8" {
		t.Fatal(out.String())
	}
	p, err := Compile(`import "go/image"; $p=image::Pt(3,4); return $p->X;`, "struct.php", true)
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
	result, err := Run(p, Options{})
	if err != nil || result.Value.I != 3 {
		t.Fatalf("%v %v", result, err)
	}
}
