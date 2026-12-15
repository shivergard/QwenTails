package php

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Set GOPHPNIK_TEST_BINARY to a packaged interpreter to validate its vendored
// networking stack. Also set GOPHPNIK_TEST_NATIVE=1 to compile the same client
// into a standalone executable and run it with an empty PATH.
func TestNetworkPackagedClient(t *testing.T) {
	binary := os.Getenv("GOPHPNIK_TEST_BINARY")
	if binary == "" {
		t.Skip("packaged binary integration")
	}
	fixture := newSSHFixture(t)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			w.Write([]byte(`{"choices":[{"message":{"content":"model answer"}}]}`))
			return
		}
		w.Write([]byte("secure"))
	}))
	defer server.Close()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("packaged Bash integration requires Bash")
	}
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	key := filepath.Join(dir, "key.pem")
	os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600)
	os.WriteFile(key, []byte(fixture.key), 0600)
	source := `<?php
import "go/net/http"; import "go/net"; import "go/crypto/tls";
import "go/golang.org/x/crypto/ssh"; import "go/github.com/pkg/sftp";
$opts=array("ca_file"=>$argv[2]);$r=http::Get($argv[1],$opts);
$c=tls::Dial($argv[3],$opts);net::Write($c,"GET / HTTP/1.0\r\nHost: localhost\r\n\r\n");
$text="";while(($part=net::Read($c))!==""){$text.=$part;}net::Close($c);
$l=net::Listen("udp","127.0.0.1:0");$a=net::Address($l);$u=net::Dial("udp",$a["local"]);
net::Write($u,"ping");$m=net::ReceiveFrom($l);net::SendTo($l,"pong",$m["address"]);$pong=net::Read($u);net::Close($u);net::Close($l);
$c=ssh::Dial($argv[4],"tester",array("private_key_file"=>$argv[6],"host_key_sha256"=>$argv[5]));
$command=ssh::Exec($c,"echo",array("stdin"=>"native"));$s=sftp::NewClient($c);
sftp::WriteFile($s,"packaged","a\x00b");$data=sftp::ReadFile($s,"packaged");sftp::Remove($s,"packaged");sftp::Close($s);ssh::Close($c);
echo $r["body"],":",strpos($text,"secure")!==false,":",$pong,":",$command["stdout"],":",$command["exit_status"],":",base64_encode($data);
$answer=llm_prompt("hello",array("base_url"=>$argv[1],"model"=>"fixture","ca_file"=>$argv[2]));
$local=go_await(go_spawn("bash_exec","printf local",array("bash_path"=>$argv[7])));
echo ":",$answer["response"],":",$answer["updated_at"]>0,":",$local["response"],":",$local["updated_at"]>0,":",$command["response"]===$command["stdout"],":",$command["updated_at"]>0;
`
	script := filepath.Join(dir, "client.php")
	os.WriteFile(script, []byte(source), 0600)
	args := []string{server.URL, ca, server.Listener.Addr().String(), fixture.address, fixture.fingerprint, key, bash}
	run := func(executable string, arguments []string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		command := exec.CommandContext(ctx, executable, arguments...)
		command.Env = []string{"PATH="}
		command.Dir = dir
		output, err := command.CombinedOutput()
		if err != nil || string(output) != "secure:1:pong:out:native:7:YQBi:model answer:1:local:1:1:1" {
			t.Fatalf("packaged client: %q %v", output, err)
		}
	}
	run(binary, append([]string{script}, args...))
	if os.Getenv("GOPHPNIK_TEST_NATIVE") != "1" {
		return
	}
	native := filepath.Join(dir, "client.bin")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "compile", "-o", native, script)
	command.Env = append(os.Environ(), "GOPROXY=off", "GOMODCACHE="+filepath.Join(dir, "empty-modcache"))
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("native compilation: %s %v", output, err)
	}
	run(native, args)
}
