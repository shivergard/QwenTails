package php

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func networkSession(t *testing.T, globals map[string]Value) *Session {
	t.Helper()
	s := NewSession(Options{Globals: globals, Stdout: io.Discard, Stderr: io.Discard, WorkDir: t.TempDir()})
	t.Cleanup(s.Close)
	return s
}
func networkEval(t *testing.T, s *Session, source string) Value {
	t.Helper()
	r, err := s.Eval(source)
	if err != nil {
		t.Fatal(err)
	}
	return r.Value
}
func assertNetworkError(t *testing.T, s *Session, source, contains string) {
	t.Helper()
	_, err := s.Eval(source)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(contains)) {
		t.Fatalf("wanted %q error; got %v", contains, err)
	}
}
func TestHTTPClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/echo", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/large":
			io.WriteString(w, strings.Repeat("x", 4096))
		case "/slow":
			<-r.Context().Done()
		default:
			data, _ := io.ReadAll(r.Body)
			w.Header().Add("X-Test", "one")
			w.Header().Add("X-Test", "two")
			w.WriteHeader(418)
			fmt.Fprintf(w, "%s:%s:%s", r.Method, r.Header.Get("X-Input"), data)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "download")
	s := networkSession(t, map[string]Value{"url": String(server.URL), "path": String(path)})
	got := networkEval(t, s, `import "go/net/http"; $r=http::Request("POST",$url."/echo",array("headers"=>array("X-Input"=>"yes"),"body"=>"a\x00b")); return array($r["status"],$r["headers"]["x-test"],$r["body"]);`)
	if got.A.Entries[0].Value.I != 418 || got.A.Entries[1].Value.A.Entries[1].Value.S != "two" || got.A.Entries[2].Value.S != "POST:yes:a\x00b" {
		t.Fatalf("bad response %+v", got)
	}
	got = networkEval(t, s, `return http::Get($url."/redirect",array("follow_redirects"=>false))["status"];`)
	if got.I != 302 {
		t.Fatal(got)
	}
	got = networkEval(t, s, `return http_get($url."/redirect")["status"];`)
	if got.I != 418 {
		t.Fatal(got)
	}
	assertNetworkError(t, s, `http_get($url."/loop",array("max_redirects"=>2));`, "redirect limit")
	assertNetworkError(t, s, `http_get($url."/large",array("max_bytes"=>8));`, "max_bytes")
	assertNetworkError(t, s, `http_get($url."/slow",array("timeout_ms"=>20));`, "deadline")
	assertNetworkError(t, s, `http_get("file:///etc/passwd");`, "http://")
	assertNetworkError(t, s, `http_get($url,array("headers"=>array("X-Test"=>"a\r\nb")));`, "header")
	assertNetworkError(t, s, `http_get($url,array("insecure"=>true));`, "unknown option")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	assertNetworkError(t, s, `http_download($url."/large",$path,array("max_bytes"=>10));`, "max_bytes")
	data, _ := os.ReadFile(path)
	if string(data) != "old" {
		t.Fatal("failed download replaced destination")
	}
	got = networkEval(t, s, `return http::Download($url."/large",$path)["bytes"];`)
	data, _ = os.ReadFile(path)
	if got.I != 4096 || len(data) != 4096 {
		t.Fatalf("download %v %d", got, len(data))
	}
	assertNetworkError(t, s, `http_download($url."/echo",$path);`, "418")
	got = networkEval(t, s, `return help("go/net/http::Get",false);`)
	if !strings.Contains(got.S, "adapter") {
		t.Fatal(got.S)
	}
}

func TestHTTPSVerification(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "secure") }))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600)
	s := networkSession(t, map[string]Value{"url": String(server.URL), "ca": String(ca)})
	assertNetworkError(t, s, `http_get($url);`, "certificate")
	got := networkEval(t, s, `return http_get($url,array("ca_file"=>$ca))["body"];`)
	if got.S != "secure" {
		t.Fatal(got)
	}
	assertNetworkError(t, s, `http_get($url,array("ca_file"=>$ca,"server_name"=>"wrong.invalid"));`, "certificate")
}

func TestSocketStreamsAndTLS(t *testing.T) {
	s := networkSession(t, nil)
	got := networkEval(t, s, `import "go/net";
$l=net::Listen("tcp","127.0.0.1:0");$a=net::Address($l);
$t=go_spawn(function($l){$c=socket_accept($l);$x=socket_read($c,4096);socket_write($c,$x);socket_close($c);},$l);
$c=net::Dial("tcp",$a["local"]);net::Write($c,"a\x00b");$x=net::Read($c,4096);$end=net::Read($c);net::Close($c);go_await($t);net::Close($l);return array($x,$end);`)
	if got.A.Entries[0].Value.S != "a\x00b" || got.A.Entries[1].Value.S != "" {
		t.Fatal(got)
	}
	networkEval(t, s, `$l=socket_listen("tcp","127.0.0.1:0");`)
	assertNetworkError(t, s, `socket_accept($l,20);`, "deadline")
	assertNetworkError(t, s, `socket_accept($l,20);`, "closed")
	if runtime.GOOS != "windows" {
		path := filepath.Join(t.TempDir(), "sock")
		unix := networkSession(t, map[string]Value{"path": String(path)})
		got = networkEval(t, unix, `$l=socket_listen("unix",$path);$c=socket_connect("unix",$path);$a=socket_accept($l);socket_write($c,"unix");$x=socket_read($a);socket_close($a);socket_close($c);socket_close($l);return $x;`)
		if got.S != "unix" {
			t.Fatal(got)
		}
	}
	// Reuse the locally generated httptest certificate for our TLS listener.
	certificateServer := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	certificate := certificateServer.TLS.Certificates[0]
	certificateServer.Close()
	dir := t.TempDir()
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certificate.Certificate[0]}), 0600)
	key, err := x509.MarshalPKCS8PrivateKey(certificate.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600)
	secure := networkSession(t, map[string]Value{"cert": String(certPath), "key": String(keyPath)})
	got = networkEval(t, secure, `import "go/crypto/tls";import "go/net";
$l=tls::Listen("127.0.0.1:0",array("cert_file"=>$cert,"key_file"=>$key));$a=net::Address($l);
$t=go_spawn(function($l){$c=socket_accept($l);socket_write($c,"verified");socket_close($c);},$l);
$c=tls::Dial($a["local"],array("ca_file"=>$cert));$x=net::Read($c);net::Close($c);go_await($t);net::Close($l);return $x;`)
	if got.S != "verified" {
		t.Fatal(got)
	}
}

func TestSocketDatagrams(t *testing.T) {
	s := networkSession(t, nil)
	got := networkEval(t, s, `$s=socket_listen("udp","127.0.0.1:0");$a=socket_address($s);$c=socket_connect("udp",$a["local"]);
socket_write($c,"ping");$m=socket_receive_from($s);socket_send_to($s,"pong",$m["address"]);$x=socket_read($c);socket_write($c,"");$empty=socket_receive_from($s);socket_close($c);socket_close($s);return array($m["data"],$x,$empty["data"]);`)
	entries := got.A.Entries
	if entries[0].Value.S != "ping" || entries[1].Value.S != "pong" || entries[2].Value.S != "" {
		t.Fatal(got)
	}
}

func TestNetworkCancellationAndCleanup(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		conn, e := listener.Accept()
		if e == nil {
			defer conn.Close()
			io.Copy(io.Discard, conn)
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	session := NewSession(Options{Context: ctx, Stdout: io.Discard, Globals: map[string]Value{"addr": String(listener.Addr().String())}})
	r, err := session.Eval(`$c=socket_connect("tcp",$addr);return $c;`)
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err = session.Eval(`socket_read($c,10,-1);`)
	if err == nil || time.Since(start) > time.Second {
		t.Fatalf("cancellation %v", err)
	}
	session.Close()
	wg.Wait()
	if !r.Value.network.closed.Load() {
		t.Fatal("network handle leaked")
	}
}

func TestHTTPRedirectCredentials(t *testing.T) {
	var mu sync.Mutex
	var auth string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = r.Header.Get("Authorization") + r.Header.Get("Cookie")
		mu.Unlock()
	}))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer origin.Close()
	s := networkSession(t, map[string]Value{"url": String(origin.URL)})
	networkEval(t, s, `http_get($url,array("headers"=>array("Authorization"=>"secret","Cookie"=>"secret")));`)
	mu.Lock()
	defer mu.Unlock()
	if auth != "" {
		t.Fatal("credentials forwarded across origins")
	}
}

func TestPacketDestinationFamily(t *testing.T) {
	ips := []net.IPAddr{{IP: net.ParseIP("::1")}, {IP: net.ParseIP("127.0.0.1")}}
	ip, err := choosePacketIP(ips, "ip4")
	if err != nil || ip.IP.To4() == nil {
		t.Fatalf("IPv4 selection: %v %v", ip, err)
	}
	if _, err := choosePacketIP(ips[:1], "ip4"); err == nil {
		t.Fatal("IPv4 socket accepted only-IPv6 lookup")
	}
	ip, err = choosePacketIP(ips, "ip")
	if err != nil || !ip.IP.Equal(ips[0].IP) {
		t.Fatalf("dual stack selection: %v %v", ip, err)
	}
	ip, err = choosePacketIP([]net.IPAddr{ips[1], ips[0]}, "ip6")
	if err != nil || ip.IP.To4() != nil {
		t.Fatalf("IPv6 selection: %v %v", ip, err)
	}
	if _, err = choosePacketIP(ips[1:], "ip6"); err == nil {
		t.Fatal("IPv6 socket accepted only-IPv4 lookup")
	}
	s := networkSession(t, nil)
	result := networkEval(t, s, `$s=socket_listen("udp4","127.0.0.1:0");$r=socket_listen("udp4","127.0.0.1:0");$a=socket_address($r);$host=str_replace("127.0.0.1","localhost",$a["local"]);socket_send_to($s,"hostname",$host);$m=socket_receive_from($r,100,1000);socket_close($s);socket_close($r);return $m["data"];`)
	if result.S != "hostname" {
		t.Fatal(result)
	}
}
