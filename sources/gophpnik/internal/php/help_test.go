package php

import (
	"bytes"
	"sort"
	"strings"
	"testing"
)

func TestFunctionDiscoveryAndHelp(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(Options{Stdout: &out})
	defer s.Close()
	result, err := s.Eval(`function user_function($a){return $a;} return get_all_functions();`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range result.Value.A.Entries {
		name := entry.Value.Text()
		names = append(names, name)
		if name == "user_function" || name == "boolval" {
			t.Fatalf("unexpected builtin %s", name)
		}
		text, err := s.vm.help(String(name))
		if err != nil || !strings.HasPrefix(text, name+"(") || !strings.Contains(text, "\n") {
			t.Errorf("incomplete help for %s: %q, %v", name, text, err)
		}
		// Required/optional and variadic parameters must match runtime arities.
		signature := strings.SplitN(text, "\n", 2)[0]
		params := strings.Count(signature, "$")
		optional := strings.Count(signature, "[")
		variadic := strings.Contains(signature, "...")
		minimum := params - optional
		if variadic {
			minimum--
		}
		limits := arities[name]
		if minimum != limits[0] || (variadic && limits[1] != -1) || (!variadic && params != limits[1]) {
			t.Errorf("%s does not match runtime arity %v", signature, limits)
		}
	}
	if !sort.StringsAreSorted(names) || len(names) != len(arities)-1 {
		t.Fatalf("bad discovery: %v", names)
	}
	for _, name := range []string{"go_spawn", "go_await", "help", "get_all_functions"} {
		if i := sort.SearchStrings(names, name); i == len(names) || names[i] != name {
			t.Errorf("missing %s", name)
		}
	}
	for _, c := range []struct{ source, want string }{
		{`echo json_encode(get_all_functions("GO_"));`, `["go_await","go_channel","go_channel_close","go_channel_len","go_channel_receive","go_channel_send","go_publish","go_spawn","go_spawn_shared","go_task_read"]`},
		{`echo json_encode(get_all_functions("not_a_function"));`, `[]`},
		{`echo count(get_all_functions(""))===count(get_all_functions());`, `1`},
	} {
		got, _, err := executeTest(t, c.source)
		if err != nil || got != c.want {
			t.Errorf("got %q, %v; want %q", got, err, c.want)
		}
	}
}

func TestHelpSubjectsAndOutput(t *testing.T) {
	var out bytes.Buffer
	s := NewSession(Options{Stdout: &out})
	defer s.Close()
	returned, err := s.Eval(`return help("EXPLODE",false);`)
	if err != nil || out.Len() != 0 || !strings.Contains(returned.Value.S, "$delimiter") || !strings.Contains(returned.Value.S, "UTF-8") {
		t.Fatalf("return mode: %+v %v output %q", returned, err, &out)
	}
	for _, source := range []string{`return help("explode");`, `return help("explode",1);`} {
		out.Reset()
		printed, err := s.Eval(source)
		if err != nil || printed.Value.Kind != "" || out.String() != returned.Value.S {
			t.Fatalf("print mode: %+v %v output %q", printed, err, &out)
		}
	}
	for _, c := range []struct {
		source   string
		contains []string
	}{
		{`function example($value,$count=2,$label="x"){return $value;} return help("example",false);`, []string{"example($value, [$count = 2], [$label = \"x\"])", "User-defined"}},
		{`$n=3; $f=function($value,$other=null)use($n){return $value;}; return help($f,false);`, []string{"Closure($value, [$other = null])", "Captured by value: $n"}},
		{`return help("Closure",false);`, []string{"anonymous function"}},
		{`$task=go_spawn("strlen","x");go_await($task);return help($task,false);`, []string{"GoTask", "go_await"}},
		{`return help("GoTask",false);`, []string{"GoTask", "go_await"}},
		{`import "go/strings";return help("go/strings::ToUpper",false);`, []string{"func(string) string", "Go export"}},
		{`namespace Demo;function named($argument){return $argument;}return help("Demo\\named",false);`, []string{"Demo\\named($argument)"}},
	} {
		out.Reset()
		result, err := s.Eval(c.source)
		if err != nil || out.Len() != 0 {
			t.Fatalf("%s: %v output %q", c.source, err, &out)
		}
		for _, want := range c.contains {
			if !strings.Contains(result.Value.S, want) {
				t.Errorf("got %q; missing %q", result.Value.S, want)
			}
		}
	}
}

func TestHelpDoesNotExecuteDefaultExpressions(t *testing.T) {
	got, _, err := executeTest(t, `function side_effect(){echo "WRONG"; return 2;} function target($arg=side_effect()){return $arg;} echo help("target",false);`)
	if err != nil || strings.Contains(got, "WRONG") || !strings.Contains(got, "$arg = <expression>") {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestHelpAndDiscoveryDiagnostics(t *testing.T) {
	for _, c := range []struct{ source, want string }{
		{`help("missing");`, "unknown function or type"},
		{`help("SomeClass");`, "ordinary PHP classes and objects are not implemented"},
		{`help(array());`, "expected a function/type name"},
		{`help(12);`, "expected a function/type name"},
		{`help("go/strings::ToUpper");`, "unknown or unimported"},
		{`get_all_functions(12);`, "filter must be a string"},
		{`get_all_functions("a","b");`, "expects"},
	} {
		_, _, err := executeTest(t, c.source)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v; want %s", c.source, err, c.want)
		}
	}
}

func TestHelpTopics(t *testing.T) {
	out, result, err := executeTest(t, `return help();`)
	if err != nil || result.Value.Kind != "" || !strings.HasPrefix(out, "Help topics\n") {
		t.Fatalf("%q %+v %v", out, result, err)
	}
	for name, topic := range helpTopics {
		if !strings.Contains(out, name) {
			t.Errorf("missing topic %s", name)
		}
		for _, function := range topic.functions {
			if _, ok := arities[function]; !ok {
				t.Errorf("topic %s references missing %s", name, function)
			}
		}
		text, err := topicHelp(name)
		if err != nil || !strings.Contains(text, topic.title) {
			t.Fatalf("%s: %q %v", name, text, err)
		}
		got, _, err := executeTest(t, `echo help("topic:`+name+`",false);`)
		if err != nil || got != text {
			t.Fatalf("topic lookup %s: %v", name, err)
		}
	}
	got, _, err := executeTest(t, `echo help(null,false)===help("topics",false),":",help("channels",false)===help("topic:channels",false);`)
	if err != nil || got != "1:1" {
		t.Fatalf("%q %v", got, err)
	}
	got, _, err = executeTest(t, `function channels($x){} echo strpos(help("channels",false),"User-defined")!==false,":",strpos(help("topic:channels",false),"Go channels")!==false;`)
	if err != nil || got != "1:1" {
		t.Fatalf("%q %v", got, err)
	}
	for _, source := range []string{`help("topic:missing");`, `help(null,false,true);`} {
		if _, _, err := executeTest(t, source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}
