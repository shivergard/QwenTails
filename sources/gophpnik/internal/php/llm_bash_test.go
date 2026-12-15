package php

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func assertUpdatedResponse(t *testing.T, result Value, want string, since int64) {
	t.Helper()
	if result.Kind != "array" || result.A == nil || len(result.A.Entries) < 2 {
		t.Fatalf("expected response array: %+v", result)
	}
	first, second := result.A.Entries[0], result.A.Entries[1]
	if first.Key.S != "response" || first.Value.Kind != "string" || first.Value.S != want {
		t.Fatalf("unexpected response: %+v", first)
	}
	if second.Key.S != "updated_at" || second.Value.Kind != "int" || second.Value.I < since || second.Value.I > time.Now().UnixMilli() {
		t.Fatalf("invalid completion timestamp: %+v", second)
	}
}

func TestLLMPrompt(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected request: %s %s %v", r.Method, r.URL.Path, r.Header)
		}
		var payload struct {
			Model       string                           `json:"model"`
			Messages    []struct{ Role, Content string } `json:"messages"`
			Stream      *bool                            `json:"stream"`
			Temperature float64                          `json:"temperature"`
			MaxTokens   int                              `json:"max_tokens"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload.Model != "model-id" || payload.Stream == nil || *payload.Stream || payload.Temperature != 0.25 || payload.MaxTokens != 42 || len(payload.Messages) != 2 {
			t.Errorf("unexpected payload: %+v", payload)
		} else if payload.Messages[0].Role != "system" || payload.Messages[0].Content != "Be brief" || payload.Messages[1].Role != "user" || payload.Messages[1].Content != "hello \"世界\"\n" {
			t.Errorf("messages changed: %+v", payload.Messages)
		}
		io.WriteString(w, `{"created":1,"choices":[{"message":{"role":"assistant","content":"Hi 世界\n"}}]}`)
	}))
	defer server.Close()
	s := networkSession(t, map[string]Value{"url": String(server.URL)})
	for _, suffix := range []string{"", "/v1", "/v1/"} {
		since := time.Now().UnixMilli()
		result := networkEval(t, s, fmt.Sprintf(`$options=array("base_url"=>$url.%q,"model"=>"model-id","system"=>"Be brief","api_key"=>"test-key","temperature"=>0.25,"max_tokens"=>42); return go_await(go_spawn("llm_prompt","hello \"世界\"\n",$options));`, suffix))
		assertUpdatedResponse(t, result, "Hi 世界\n", since)
		if len(result.A.Entries) != 2 {
			t.Fatal("LLM result must contain two fields")
		}
	}
}

func TestLLMPromptFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		switch strings.Split(r.URL.Path, "/")[1] {
		case "slow":
			<-r.Context().Done()
		case "status":
			w.WriteHeader(401)
			io.WriteString(w, `{"error":"unauthorized"}`)
		case "redirect":
			http.Redirect(w, r, "/unexpected", 307)
		case "large":
			io.WriteString(w, strings.Repeat("x", 1024))
		case "invalid":
			io.WriteString(w, "not JSON")
		case "empty":
			io.WriteString(w, `{"choices":[]}`)
		case "null":
			io.WriteString(w, `{"choices":[{"message":{"content":null}}]}`)
		case "error":
			io.WriteString(w, `{"error":{"message":"failed"}}`)
		default:
			io.WriteString(w, `{"choices":[{"message":{"content":""}}]}`)
		}
	}))
	defer server.Close()
	s := networkSession(t, map[string]Value{"url": String(server.URL)})
	for _, c := range []struct{ path, extra, want string }{
		{"slow", `,"timeout_ms"=>20`, "deadline"},
		{"status", "", "HTTP 401"}, {"redirect", "", "HTTP 307"},
		{"large", `,"max_bytes"=>20`, "max_bytes"},
		{"invalid", "", "invalid LLM JSON"}, {"empty", "", "choices[0]"},
		{"null", "", "choices[0]"}, {"error", "", "error object"},
	} {
		assertNetworkError(t, s, fmt.Sprintf(`llm_prompt("hello",array("base_url"=>$url.%q,"model"=>"m"%s));`, "/"+c.path, c.extra), c.want)
	}
	for _, c := range []struct{ source, want string }{
		{`llm_prompt("hi");`, "model"},
		{`llm_prompt(123);`, "prompt must be a string"},
		{`llm_prompt("hi",array("base_url"=>"file:///tmp/model","model"=>"m"));`, "base_url"},
		{`llm_prompt("hi",array("model"=>"m","temperature"=>3));`, "temperature"},
		{`llm_prompt("hi",array("model"=>"m","max_tokens"=>0));`, "max_tokens"},
		{`llm_prompt("hi",array("model"=>"m","stream"=>true));`, "unknown option"},
	} {
		assertNetworkError(t, s, c.source, c.want)
	}
	assertUpdatedResponse(t, networkEval(t, s, `return llm_prompt("hi",array("base_url"=>$url,"model"=>"m"));`), "", 0)
}

func requireBash(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("Bash is not installed")
	}
}

func TestBashExec(t *testing.T) {
	requireBash(t)
	dir := t.TempDir()
	s := networkSession(t, map[string]Value{
		"dir":     String(dir),
		"command": String(`read -r input; printf '%s:%s:%s' "$input" "$TEST_GOPHPNIK" "$PWD"; printf err >&2; exit 7`),
	})
	since := time.Now().UnixMilli()
	result := networkEval(t, s, `return bash_exec($command,array("stdin"=>"hello\n","env"=>array("TEST_GOPHPNIK"=>"world"),"cwd"=>$dir));`)
	assertUpdatedResponse(t, result, "hello:world:"+dir, since)
	stdout, _ := result.A.Get(String("stdout"))
	stderr, _ := result.A.Get(String("stderr"))
	status, _ := result.A.Get(String("exit_status"))
	if stdout.S != "hello:world:"+dir || stderr.S != "err" || status.I != 7 {
		t.Fatal(result)
	}
	result = networkEval(t, s, `return go_await(go_spawn("bash_exec","printf 'a\\0b'"));`)
	assertUpdatedResponse(t, result, "a\x00b", since)
	assertUpdatedResponse(t, networkEval(t, s, `return bash_exec("");`), "", since)
	for _, c := range []struct{ source, want string }{
		{`bash_exec("printf 12345",array("max_bytes"=>3));`, "max_bytes"},
		{`bash_exec("printf 12345 >&2",array("max_bytes"=>3));`, "max_bytes"},
		{`bash_exec("",array("bash_path"=>"/nonexistent/gophpnik-bash"));`, "Bash execution"},
		{`bash_exec("",array("env"=>array("BAD=NAME"=>"x")));`, "env"},
		{`bash_exec("",array("timeout_ms"=>0));`, "timeout_ms"},
		{`bash_exec(123);`, "command"},
	} {
		assertNetworkError(t, s, c.source, c.want)
	}
}

func TestBashCancellation(t *testing.T) {
	requireBash(t)
	switch runtime.GOOS {
	case "linux", "darwin", "freebsd", "openbsd", "netbsd", "dragonfly":
	default:
		t.Skip("process group cancellation requires Unix")
	}
	dir := t.TempDir()
	s := networkSession(t, map[string]Value{"dir": String(dir)})
	start := time.Now()
	assertNetworkError(t, s, `bash_exec("(sleep 0.2; printf orphan > marker) & wait",array("cwd"=>$dir,"timeout_ms"=>30));`, "deadline")
	if time.Since(start) > time.Second {
		t.Fatal("Bash timeout did not interrupt pipeline")
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(dir, "marker")); !os.IsNotExist(err) {
		t.Fatalf("child survived cancellation: %v", err)
	}

	// Cancel through the VM/session context with no per-command timeout.
	s2 := networkSession(t, nil)
	done := make(chan error, 1)
	go func() { _, err := s2.Eval(`bash_exec("sleep 10",array("timeout_ms"=>-1));`); done <- err }()
	time.Sleep(30 * time.Millisecond)
	s2.Close()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "canceled") {
			t.Fatalf("expected cancellation, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("VM cancellation did not stop Bash")
	}
}
