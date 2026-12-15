package php

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestGoImports(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"strings", `import "go/strings"; echo strings::ToUpper("héllo"),':',strings::Join(array("a","b"),"/");`, "HÉLLO:a/b"},
		{"alias", `import 'go/encoding/hex' as codec; echo codec::EncodeToString("\x00\xff");`, "00ff"},
		{"bytes", `import "go/bytes"; echo bytes::Join(bytes::Split("a:b",":"),"/");`, "a/b"},
		{"tuple", `import "go/strings"; $x=strings::Cut("a:b",":"); echo $x[0],$x[1],$x[2];`, "ab1"},
		{"error_success", `import "go/strconv"; $x=strconv::Atoi("42"); echo $x[0],':',is_null($x[1]);`, "42:1"},
		{"error_failure", `import "go/strconv"; $x=strconv::Atoi("oops"); echo $x[0],':',is_string($x[1]);`, "0:1"},
		{"constant", `import "go/math"; echo math::Sqrt(81),':',math::Pi>3;`, "9:1"},
		{"variadic", `import "go/fmt"; import "go/path"; echo fmt::Sprintf("%s:%d:%t","x",12,true),':',path::Join("a","b","..","c");`, "x:12:true:a/c"},
		{"zero_variadic", `import "go/path"; echo path::Join();`, ""},
		{"hash", `import "go/crypto/sha256" as sha; import "go/encoding/hex"; echo hex::EncodeToString(sha::Sum256("abc"));`, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{"base64", `import "go/encoding/base64"; import "go/encoding/hex"; $r=base64::DecodeString(base64::EncodeToString("\x00\xff")); echo hex::EncodeToString($r[0]),':',is_null($r[1]);`, "00ff:1"},
		{"json", `import "go/encoding/json"; $x=json::Decode('{"a":[1,true,null],"b":"hi"}'); echo $x[0]["b"],':',$x[0]["a"][0],':',is_null($x[1]); $r=json::Marshal(array("a"=>array(1,true,null))); echo ':',$r[0];`, "hi:1:1:{\"a\":[1,true,null]}"},
		{"regexp", `import "go/regexp"; $x=regexp::MatchString("^a+$","aaa"); echo $x[0],':',is_null($x[1]); $x=regexp::MatchString("[","a"); echo ':',is_string($x[1]);`, "1:1:1"},
		{"hoisting", `echo upper("ok"); function upper($x){return strings::ToUpper($x);} import "go/strings";`, "OK"},
		{"closure", `import "go/strings"; $f=function($s){return strings::ToUpper($s);}; echo $f("ok");`, "OK"},
		{"default", `import "go/math"; function f($pi=math::Pi){return $pi>3;} echo f();`, "1"},
		{"namespaces", `namespace A; import "go/strings" as lib; function f(){return lib::ToUpper("a");} namespace B; import "go/path" as lib; echo \A\f(),':',lib::Base("a/b");`, "A:b"},
		{"contextual_keyword", `function import($x){return $x;} echo import("still PHP");`, "still PHP"},
		{"value_semantics", `import "go/strconv"; $x="a"; echo strconv::AppendInt($x,2,10),':',$x;`, "a2:a"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := executeTest(t, c.source)
			if err != nil || got != c.want {
				t.Fatalf("got %q, error %v; want %q", got, err, c.want)
			}
		})
	}
}
func TestGoImportDiagnostics(t *testing.T) {
	cases := []struct{ source, contains string }{
		{`import "go/not-present";`, "unavailable Go package"},
		{`import "os";`, "unavailable Go package"},
		{`import "go/*";`, "unavailable Go package"},
		{`echo strings::ToUpper("x");`, "unknown Go import alias"},
		{`import "go/strings"; echo strings::toupper("x");`, "unknown Go export"},
		{`import "go/strings"; echo strings::ToUpper;`, "function call"},
		{`import "go/math"; echo math::Pi();`, "constant"},
		{`import "go/strings"; import "go/strings";`, "duplicate Go import alias"},
		{`function f(){import "go/strings";}`, "file top level"},
		{`if(true){import "go/strings";}`, "file top level"},
		{`import "go/$dynamic";`, "literal package path"},
		{`namespace A; import "go/strings"; namespace B; echo strings::ToUpper("x");`, "unknown Go import alias"},
	}
	for _, c := range cases {
		_, err := Compile(c.source, "bad.php", true)
		if err == nil || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: %v; want %s", c.source, err, c.contains)
		}
	}
}
func TestGoCallDiagnostics(t *testing.T) {
	cases := []struct{ source, contains string }{
		{`import "go/strings"; echo strings::ToUpper(123);`, "argument 1"},
		{`import "go/strings"; echo strings::ToUpper();`, "expected 1 arguments"},
		{`import "go/strings"; echo strings::ToUpper("a","b");`, "got 2"},
		{`import "go/strings"; echo strings::Join(array("a"=>"b"),",");`, "cannot convert"},
		{`import "go/strings"; echo strings::IndexByte("abc",256);`, "argument 2"},
		{`import "go/strings"; echo strings::IndexByte("abc",-1);`, "argument 2"},
		{`import "go/strings"; echo strings::Repeat("a",-1);`, "Go panic"},
		{`import "go/strconv"; echo strconv::FormatUint(-1,10);`, "cannot convert"},
	}
	for _, c := range cases {
		_, _, err := executeTest(t, c.source)
		if err == nil || !strings.Contains(err.Error(), c.contains) {
			t.Errorf("%s: %v; want %s", c.source, err, c.contains)
		}
	}
}
func TestGoConversions(t *testing.T) {
	if _, err := fromGo(reflect.ValueOf(uint64(math.MaxUint64)), 0); err == nil {
		t.Error("unsigned overflow accepted")
	}
	v, err := toGo(Int(128), reflect.TypeOf(int8(0)), 0)
	if err == nil {
		t.Errorf("narrow integer accepted: %v", v)
	}
	if _, err := toGo(Float(1e100), reflect.TypeOf(float32(0)), 0); err == nil {
		t.Error("float overflow accepted")
	}
	if _, err := toGo(String("abc"), reflect.TypeOf([2]byte{}), 0); err == nil {
		t.Error("wrong array size accepted")
	}
	v, err = toGo(String("\x00\xff"), reflect.TypeOf([2]byte{}), 0)
	if err != nil || v.Interface() != [2]byte{0, 255} {
		t.Fatalf("byte array %v %v", v, err)
	}
	original := map[string]any{"b": true, "a": []any{int64(3), nil, "x"}}
	converted, err := fromGo(reflect.ValueOf(original), 0)
	if err != nil {
		t.Fatal(err)
	}
	if converted.A.Entries[0].Key.S != "a" {
		t.Fatal("map order not deterministic")
	}
	v, err = toGo(converted, reflect.TypeOf(original), 0)
	if err != nil || !reflect.DeepEqual(v.Interface(), original) {
		t.Fatalf("round trip %v %v", v, err)
	}
	cycle := map[string]any{}
	cycle["self"] = cycle
	if _, err := fromGo(reflect.ValueOf(cycle), 0); err == nil {
		t.Error("cyclic result accepted")
	}
	if goTypeSupported(reflect.TypeOf(func() {}), false) {
		t.Error("callback should require wrapper")
	}
	if goTypeSupported(reflect.TypeOf(new(int)), false) {
		t.Error("pointer should require wrapper")
	}
}
func TestGoBindingSelection(t *testing.T) {
	p, err := Compile(`import "go/strings"; echo strings::ToUpper("x");`, "test.php", true)
	if err != nil {
		t.Fatal(err)
	}
	files, err := GoBindingFiles(p)
	if err != nil || !reflect.DeepEqual(files, map[string]bool{"gopkg_strings.go": true}) {
		t.Fatalf("bindings %v %v", files, err)
	}
	p.GoImports = nil
	if _, err := callGo(p, "go/strings\x00ToUpper", []Value{String("x")}, true); err == nil {
		t.Fatal("call without import accepted")
	}
	// Old bytecode remains readable and executable.
	p.Version = 1
	p.Main = []Instruction{{Op: "push", V: Int(7)}, {Op: "return"}}
	data, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	p, err = Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Run(p, Options{})
	if err != nil || result.Value.I != 7 {
		t.Fatalf("v1 compatibility: %v %v", result, err)
	}
}
