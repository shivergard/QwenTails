package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestREPLHelpDuringMultiline(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		name := "piped"
		if terminal {
			name = "terminal"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "session.php")
			before := "$n=7;\nfunction documented($value) { return $value; }\nfunction pending($value) {\n"
			after := "return documented($value)+1;\n}\necho 'RESULT=', pending($n), ':', $n, '\\n';\n"
			input := before + "  :help  \n:help\tchannels\n:help strlen\n:help documented\n" + after + ":save " + path + "\n:quit\n"
			var out, errOut bytes.Buffer
			code := replWithTerminal(context.Background(), strings.NewReader(input), &out, &errOut, true, terminal)
			if code != 0 || errOut.Len() != 0 {
				t.Fatalf("code %d, errors %s, output %s", code, &errOut, &out)
			}
			for _, want := range []string{"Help topics", "Go channels", "strlen(string $string)", "documented($value)", "RESULT=8:7"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("missing %q in output: %s", want, &out)
				}
			}
			// The next prompt still requests continuation after help.
			if !strings.Contains(out.String(), "User-defined PHP function; parameter and return types are dynamic.\n... > ") {
				t.Errorf("multiline prompt was not restored: %s", &out)
			}
			exported, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(exported) != "<?php\n"+before+after {
				t.Fatalf("help changed PHP transcript: %q", exported)
			}
		})
	}
}

func TestREPLHelpErrorPreservesMultiline(t *testing.T) {
	// An invalid subject must neither execute PHP nor break the unfinished block.
	input := "$n=0;\nif (true) {\n:help missing\n:help '); $n=99; echo 'INJECTED'; //\n$n++;\n}\necho 'RESULT=', $n;\n:quit\n"
	var out, errOut bytes.Buffer
	code := repl(context.Background(), strings.NewReader(input), &out, &errOut, false)
	if code != 0 || out.String() != "RESULT=1" || strings.Count(errOut.String(), "php53: help:") != 2 {
		t.Fatalf("code %d, output %q, errors %s", code, &out, &errOut)
	}
}
