package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"php53/internal/php"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixtureServer(t *testing.T, files map[string]string, router string) *devServer {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if router != "" {
		router = filepath.Join(root, router)
	}
	s, err := newDevServer(root, router, 10000, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}
func request(s *devServer, method, url, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
func TestServerPHPRequests(t *testing.T) {
	s := fixtureServer(t, map[string]string{
		"index.php": `<?php header("Content-Type: application/json"); http_response_code(201); echo json_encode(array("get"=>$_GET,"post"=>$_POST,"cookie"=>$_COOKIE,"method"=>$_SERVER["REQUEST_METHOD"],"sapi"=>PHP_SAPI));`,
		"input.php": `<?php echo file_get_contents("php://input");`,
		"env.php":   `<?php import "go/strings"; echo strings::ToUpper($_SERVER["PATH_INFO"]),":",$_SERVER["SCRIPT_NAME"],":",file_get_contents("data.txt");`,
		"data.txt":  "data",
	}, "")
	w := request(s, "POST", "http://localhost/?a[]=1&a[]=2", "name=joe&nested[x]=ok", map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Cookie": "token=hello%20there"})
	if w.Code != 201 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body)
	}
	for _, want := range []string{`"a":["1","2"]`, `"name":"joe"`, `"nested":{"x":"ok"}`, `"token":"hello there"`, `"method":"POST"`, `"sapi":"cli-server"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("missing %s: %s", want, w.Body)
		}
	}
	w = request(s, "POST", "http://localhost/input.php", `{"raw":true}`, map[string]string{"Content-Type": "application/json"})
	if w.Body.String() != `{"raw":true}` {
		t.Fatal(w.Body.String())
	}
	w = request(s, "GET", "http://localhost/env.php/foo", "", nil)
	if w.Code != 200 || w.Body.String() != "/FOO:/env.php:data" {
		t.Fatalf("path info: %d %s", w.Code, w.Body)
	}
	w = request(s, "HEAD", "http://localhost/index.php", "", nil)
	if w.Code != 201 || w.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %s", w.Code, w.Body)
	}
}
func TestServerStaticAndErrors(t *testing.T) {
	s := fixtureServer(t, map[string]string{"ok.txt": "static", "sub/index.html": "index", "bad.php": "<?php class Unsupported {}", "boom.php": "<?php echo 'partial';missing();", "loop.php": "<?php while(true){}", ".env": "secret", "lib.inc": "secret"}, "")
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/ok.txt", 200, "static"}, {"/sub/", 200, "index"}, {"/missing", 404, "404 page not found\n"},
		{"/bad.php", 500, "Internal Server Error\n"}, {"/boom.php", 500, "Internal Server Error\n"}, {"/loop.php", 500, "Internal Server Error\n"},
		{"/.env", 403, "Forbidden\n"}, {"/%2e%2e/ok.txt", 403, "Forbidden\n"}, {"/lib.inc", 403, "Forbidden\n"},
	} {
		w := request(s, "GET", "http://localhost"+tc.path, "", nil)
		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Errorf("%s: %d %q", tc.path, w.Code, w.Body.String())
		}
	}
	w := request(s, "GET", "http://localhost/sub?x=1", "", nil)
	if w.Code != 308 || w.Header().Get("Location") != "/sub/?x=1" {
		t.Fatalf("directory redirect: %d %v", w.Code, w.Header())
	}
	w = request(s, "GET", "http://localhost/ok.txt", "", map[string]string{"Range": "bytes=1-3"})
	if w.Code != 206 || w.Body.String() != "tat" {
		t.Fatalf("range: %d %s", w.Code, w.Body)
	}
	w = request(s, "POST", "http://localhost/ok.txt", "", nil)
	if w.Code != 405 {
		t.Fatal(w.Code)
	}
	if err := os.Symlink(filepath.Join(t.TempDir(), "outside"), filepath.Join(s.root, "link")); err == nil {
		outside := t.TempDir()
		_ = os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0600)
		if err := os.Symlink(outside, filepath.Join(s.root, "escape")); err != nil {
			t.Fatal(err)
		}
		w = request(s, "GET", "http://localhost/escape/secret.txt", "", nil)
		if w.Code != 403 {
			t.Fatalf("symlink: %d %s", w.Code, w.Body)
		}
		if err := os.Symlink(filepath.Join(s.root, "bad.php"), filepath.Join(s.root, "disguised.txt")); err != nil {
			t.Fatal(err)
		}
		w = request(s, "GET", "http://localhost/disguised.txt", "", nil)
		if w.Code != 500 {
			t.Fatalf("PHP alias served raw: %d %s", w.Code, w.Body)
		}
	}
}
func TestServerRouterAndIsolation(t *testing.T) {
	s := fixtureServer(t, map[string]string{
		"router.php": `<?php if($_SERVER["REQUEST_URI"]=="/asset.txt"){return false;} $x=isset($x)?$x+1:1; header("X-Router: yes"); echo $x,":",$_GET["id"];`, "asset.txt": "asset",
	}, "router.php")
	w := request(s, "GET", "http://localhost/asset.txt", "", nil)
	if w.Body.String() != "asset" {
		t.Fatal(w.Body.String())
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			w := request(s, "GET", fmt.Sprintf("http://localhost/api?id=%d", i), "", nil)
			if w.Body.String() != fmt.Sprintf("1:%d", i) || w.Header().Get("X-Router") != "yes" {
				t.Errorf("isolation: %s %v", w.Body, w.Header())
			}
		}(i)
	}
	wg.Wait()
}
func TestServerLimitsAndBadForms(t *testing.T) {
	s := fixtureServer(t, map[string]string{"index.php": "<?php echo 'ok';"}, "")
	for _, tc := range []struct {
		url, body, ctype string
		status           int
	}{
		{"http://localhost/?bad=%zz", "", "", 400},
		{"http://localhost/", "x[=bad", "application/x-www-form-urlencoded", 400},
		{"http://localhost/", "body", "multipart/form-data; boundary=x", 415},
		{"http://localhost/", string(bytes.Repeat([]byte("x"), requestLimit+1)), "text/plain", 413},
	} {
		w := request(s, "POST", tc.url, tc.body, map[string]string{"Content-Type": tc.ctype})
		if w.Code != tc.status {
			t.Errorf("status %d, want %d", w.Code, tc.status)
		}
	}
}
func TestFormValues(t *testing.T) {
	v, err := formValues("x=first&x=last&a[]=one&a[]=two&user[name]=Ann&dot.name=yes")
	if err != nil {
		t.Fatal(err)
	}
	// Exercise PHP key conversion using the ordinary interpreter value model.
	if len(v.A.Entries) != 4 {
		t.Fatal(v)
	}
	if _, err := formValues("bad[unterminated=x"); err == nil {
		t.Fatal("malformed form accepted")
	}
}
func TestServerRealHTTP(t *testing.T) {
	s := fixtureServer(t, map[string]string{"index.php": `<?php header("Location: /done",true,303); setcookie("token","ok",0,"/"); echo "redirect";`}, "")
	server := httptest.NewServer(s)
	defer server.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 303 || response.Header.Get("Location") != "/done" || len(response.Cookies()) != 1 {
		t.Fatalf("%+v", response)
	}
}

func TestServerSharedTasksAcrossRequests(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	binding := fmt.Sprintf("go/shared_http_%d", time.Now().UnixNano())
	php.RegisterGoPackage(binding, "gopkg_sharedhttpcheck.go", map[string]any{
		"Block": func() { close(entered); <-release },
	})
	s := fixtureServer(t, map[string]string{
		"start.php": fmt.Sprintf(`<?php import %q as test;
   echo go_spawn_shared(function(){
    header("X-Worker: private"); http_response_code(201);
    go_publish(array("progress"=>50)); echo "working";
    test::Block(); go_publish(array("progress"=>100)); return "Finished";
   });`, binding),
		"read.php":    `<?php header("Content-Type: application/json"); echo json_encode(go_task_read($_GET["id"]));`,
		"forever.php": `<?php echo go_spawn_shared(function(){while(true){}});`,
	}, "")
	w := request(s, "GET", "http://localhost/start.php", "", nil)
	id := w.Body.String()
	if w.Code != 200 || len(id) != 48 || w.Header().Get("X-Worker") != "" {
		t.Fatalf("start: %d %q %v", w.Code, id, w.Header())
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not enter blocking adapter")
	}
	read := func() map[string]any {
		w := request(s, "GET", "http://localhost/read.php?id="+id, "", nil)
		var v map[string]any
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Errorf("read: %d %q", w.Code, w.Body.String())
		}
		return v
	}
	// The creating request's context is already cancelled by execute().
	var readers sync.WaitGroup
	for i := 0; i < 16; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			v := read()
			data, _ := v["data"].(map[string]any)
			if v["status"] != "running" || v["output"] != "working" || data["progress"] != float64(50) {
				t.Errorf("running: %#v", v)
			}
		}()
	}
	readers.Wait()
	unrelated := fixtureServer(t, map[string]string{"read.php": `<?php echo json_encode(go_task_read($_GET["id"]));`}, "")
	if w := request(unrelated, "GET", "http://localhost/read.php?id="+id, "", nil); w.Body.String() != "false" {
		t.Fatalf("server registry leaked: %q", w.Body.String())
	}
	unblock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		v := read()
		if v["status"] == "completed" {
			data, _ := v["data"].(map[string]any)
			if v["result"] != "Finished" || v["output"] != "working" || data["progress"] != float64(100) || v["error"] != nil {
				t.Fatal(v)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("task did not complete: %#v", v)
		}
		time.Sleep(time.Millisecond)
	}
	if v := read(); v["result"] != "Finished" || v["output"] != "working" {
		t.Fatalf("read consumed state: %#v", v)
	}
	s.maxSteps = 0
	id = request(s, "GET", "http://localhost/forever.php", "", nil).Body.String()
	s.Close()
	deadline = time.Now().Add(5 * time.Second)
	for {
		v := read()
		if v["status"] == "cancelled" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server close did not cancel task: %#v", v)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestServerChannelAndBoltAcrossRequests(t *testing.T) {
	database := filepath.Join(t.TempDir(), "persistent.db")
	s := fixtureServer(t, map[string]string{
		"send.php": fmt.Sprintf(`<?php $c=go_channel(10,"requests");go_channel_send($c,$_GET["value"]);$d=bolt_open(%q);bolt_put($d,"messages","latest",$_GET["value"]);echo "sent";`, database),
		"read.php": fmt.Sprintf(`<?php $r=go_channel_receive(go_channel(10,"requests"),0);$d=bolt_open(%q);echo json_encode(array("message"=>$r,"stored"=>bolt_get($d,"messages","latest")));`, database),
	}, "")
	if w := request(s, "GET", "http://localhost/send.php?value=hello", "", nil); w.Code != 200 || w.Body.String() != "sent" {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
	w := request(s, "GET", "http://localhost/read.php", "", nil)
	if w.Code != 200 || w.Body.String() != `{"message":{"value":"hello","ok":true,"closed":false,"timeout":false},"stored":"hello"}` {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
	s.Close()
	// A new server registry has an empty channel but reads persisted database data.
	replacement, err := newDevServer(s.root, "", 10000, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer replacement.Close()
	w = request(replacement, "GET", "http://localhost/read.php", "", nil)
	if w.Code != 200 || w.Body.String() != `{"message":{"value":null,"ok":false,"closed":false,"timeout":true},"stored":"hello"}` {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
}
