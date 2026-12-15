//go:build !js && !wasip1 && !plan9

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestREPLStoredFunctionAutoloadPreloadAndReset(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOPHPNIK_FUNCTION_DB", filepath.Join(dir, "functions.db"))
	var out, errOut bytes.Buffer
	code := repl(context.Background(), strings.NewReader("function saved(){return 42;}\nstoreFunction('saved');\n:quit\n"), &out, &errOut, false)
	if code != 0 || errOut.Len() != 0 {
		t.Fatalf("store: %d %s", code, &errOut)
	}
	preload := filepath.Join(dir, "preload.php")
	if err := os.WriteFile(preload, []byte("<?php $preloaded=saved();"), 0600); err != nil {
		t.Fatal(err)
	}
	input := ":help saved\necho $preloaded;\nunstoreFunction('saved');\necho saved();\n:reset\necho ':',function_exists('saved');\n:quit\n"
	out.Reset()
	errOut.Reset()
	code = replWithPreload(context.Background(), strings.NewReader(input), &out, &errOut, false, false, nil, preload)
	if code != 0 || errOut.Len() != 0 || !strings.Contains(out.String(), "saved()") || !strings.HasSuffix(out.String(), "4242:") {
		t.Fatalf("autoload: %d %s %s", code, &out, &errOut)
	}
}

func TestServerStoredFunctionsAcrossRequests(t *testing.T) {
	t.Setenv("GOPHPNIK_FUNCTION_DB", filepath.Join(t.TempDir(), "functions.db"))
	files := map[string]string{
		"save.php":    `<?php function saved(){return "one";}echo storeFunction("saved");`,
		"read.php":    `<?php echo saved();`,
		"replace.php": `<?php function replacement(){return "two";}echo storeFunction("saved","replacement");`,
		"local.php":   `<?php function saved(){return "local";}echo saved();`,
		"remove.php":  `<?php echo unstoreFunction("saved");`,
		"exists.php":  `<?php echo function_exists("saved")?"yes":"no";`,
	}
	s := fixtureServer(t, files, "")
	for _, tc := range []struct{ path, want string }{
		{"save.php", "1"}, {"read.php", "one"}, {"replace.php", "1"}, {"read.php", "two"}, {"local.php", "local"}, {"read.php", "two"},
	} {
		response := request(s, "GET", "http://localhost/"+tc.path, "", nil)
		if response.Code != 200 || response.Body.String() != tc.want {
			t.Fatalf("%s: %d %s", tc.path, response.Code, response.Body)
		}
	}
	// An independent server also loads the on-disk definition.
	other := fixtureServer(t, files, "")
	response := request(other, "GET", "http://localhost/read.php", "", nil)
	if response.Code != 200 || response.Body.String() != "two" {
		t.Fatalf("new server: %d %s", response.Code, response.Body)
	}
	request(other, "GET", "http://localhost/remove.php", "", nil)
	response = request(s, "GET", "http://localhost/exists.php", "", nil)
	if response.Code != 200 || response.Body.String() != "no" {
		t.Fatalf("delete: %d %s", response.Code, response.Body)
	}
}
