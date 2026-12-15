package php

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestScandir(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{"z.txt", "A.txt", ".hidden"} {
		if err := os.WriteFile(filepath.Join(directory, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(directory, "folder"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, source, want string }{
		{"absolute", `echo json_encode(scandir($directory));`, `[".","..",".hidden","A.txt","folder","z.txt"]`},
		{"relative", `echo json_encode(scandir("."));`, `[".","..",".hidden","A.txt","folder","z.txt"]`},
		{"ascending", `echo json_encode(scandir(".",0));`, `[".","..",".hidden","A.txt","folder","z.txt"]`},
		{"descending", `echo json_encode(scandir(".",1));`, `["z.txt","folder","A.txt",".hidden","..","."]`},
		{"nonzero_flag", `echo json_encode(scandir(".",2));`, `["z.txt","folder","A.txt",".hidden","..","."]`},
		{"empty_directory", `echo json_encode(scandir("folder"));`, `[".",".."]`},
		{"missing", `var_dump(scandir("missing"));`, "bool(false)\n"},
		{"file", `var_dump(scandir("z.txt"));`, "bool(false)\n"},
		{"empty_path", `var_dump(scandir(""));`, "bool(false)\n"},
		{"nul_path", `var_dump(scandir(".\0"));`, "bool(false)\n"},
		{"goroutine", `echo json_encode(go_await(go_spawn("scandir","folder")));`, `[".",".."]`},
		{"discovery", `echo function_exists("scandir"),":",implode(",",get_all_functions("scandir")),":",strpos(help("scandir",false),'$directory')!==false;`, "1:scandir:1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			program, err := Compile(test.source, "scandir.php", true)
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			_, err = Run(program, Options{Stdout: &output, WorkDir: directory, Globals: map[string]Value{"directory": String(directory)}})
			if err != nil || output.String() != test.want {
				t.Fatalf("got %q, %v; want %q", &output, err, test.want)
			}
		})
	}
}
