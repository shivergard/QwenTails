package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestREPLVarsDuringMultiline(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		name := "piped"
		if terminal {
			name = "terminal"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "session.php")
			before := "$n=7;\nfunction increment(){\n"
			after := "$n++;\nreturn $n;\n}\necho 'RESULT=',increment(),':',$n;\n"
			input := before + "  :vars  \n" + after + ":vars\n:save " + path + "\n:quit\n"
			var out, errOut bytes.Buffer
			code := replWithTerminal(context.Background(), strings.NewReader(input), &out, &errOut, true, terminal)
			if code != 0 || errOut.Len() != 0 {
				t.Fatalf("code %d, errors %s, output %s", code, &errOut, &out)
			}
			for _, want := range []string{"$n = int(7)\n... > ", "$n = int(8)\n", "$argc = int(1)", "$_SERVER = array(", "RESULT=8:8"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("missing %q in output: %s", want, &out)
				}
			}
			exported, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(exported) != "<?php\n"+before+after {
				t.Fatalf("vars changed PHP transcript: %q", exported)
			}
		})
	}
}

func TestREPLVarsPendingAndReset(t *testing.T) {
	input := "$n=7;\nif(true){\n$n=8;\n$pending=9;\n:vars\n:cancel\n:reset\n:vars\n:quit\n"
	var out, errOut bytes.Buffer
	code := repl(context.Background(), strings.NewReader(input), &out, &errOut, false)
	if code != 0 || errOut.Len() != 0 {
		t.Fatalf("code %d, errors %s", code, &errOut)
	}
	if strings.Count(out.String(), "$n = int(7)") != 1 || strings.Contains(out.String(), "$pending") || strings.Contains(out.String(), "$n = int(8)") {
		t.Fatalf("vars executed pending input or retained reset state: %s", &out)
	}
	if strings.Count(out.String(), "Variables (") != 2 {
		t.Fatalf("missing vars output: %s", &out)
	}
}
