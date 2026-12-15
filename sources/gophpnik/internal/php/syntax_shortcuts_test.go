package php

import "testing"

func TestSyntaxShortcuts(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`function hello(){echo "hello";} hello;`, "hello"},
		{`clear;`, "\x1b[2J\x1b[H"},
		{`$digit=42; "%s", $digit; " %04d %%", 7;`, "42 0007 %"},
		{`"hello"; ' world';`, "hello world"},
		{`$x=3; "value=$x:%d", $x+1;`, "value=3:4"},
		{`echo ["a","b","c"] select 1;`, "b"},
		{`$a=["key"=>7,];echo count([]),$a["key"];`, "07"},
		{`$a=[[1,2],[3,4]]; echo $a select 1 select 0;`, "3"},
		{`$a=[10,20,30]; echo $a select (1+1),":",$a select 1+2;`, "30:22"},
		{`function select(){return 9;} echo select();`, "9"},
		{`namespace Test; function hello(){"%s", "OK";} hello;`, "OK"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			out, _, err := executeTest(t, tc.source)
			if err != nil || out != tc.want {
				t.Fatalf("output=%q want=%q err=%v", out, tc.want, err)
			}
		})
	}
	if _, _, err := executeTest(t, `strlen;`); err == nil {
		t.Fatal("missing required argument accepted")
	}
	if InputComplete(`"%s",`) {
		t.Fatal("unfinished format statement treated as complete")
	}
}
