package php

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type sshFixture struct{ address, fingerprint, key, encrypted, hosts, dir string }

func newSSHFixture(t *testing.T) *sshFixture {
	t.Helper()
	_, hostKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(hostKey)
	if err != nil {
		t.Fatal(err)
	}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	clientSigner, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(private, "")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	config := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if c.User() == "tester" && string(p) == "password" {
				return nil, nil
			}
			return nil, fmt.Errorf("bad credentials")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == "tester" && bytes.Equal(k.Marshal(), clientSigner.PublicKey().Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("bad key")
		},
	}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	connections := map[net.Conn]bool{}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			raw, e := listener.Accept()
			if e != nil {
				return
			}
			mu.Lock()
			connections[raw] = true
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer raw.Close()
				defer func() { mu.Lock(); delete(connections, raw); mu.Unlock() }()
				conn, chans, requests, e := ssh.NewServerConn(raw, config)
				if e != nil {
					return
				}
				defer conn.Close()
				go ssh.DiscardRequests(requests)
				done := make(chan struct{})
				go func() { conn.Wait(); close(done) }()
				var sessions sync.WaitGroup
				for incoming := range chans {
					if incoming.ChannelType() != "session" {
						incoming.Reject(ssh.UnknownChannelType, "session only")
						continue
					}
					ch, reqs, e := incoming.Accept()
					if e != nil {
						continue
					}
					sessions.Add(1)
					go func() {
						defer sessions.Done()
						defer ch.Close()
						for req := range reqs {
							switch req.Type {
							case "env":
								req.Reply(true, nil)
							case "subsystem":
								var subsystem struct{ Name string }
								if ssh.Unmarshal(req.Payload, &subsystem) != nil || subsystem.Name != "sftp" {
									req.Reply(false, nil)
									continue
								}
								req.Reply(true, nil)
								server, e := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(dir))
								if e != nil {
									return
								}
								server.Serve()
								server.Close()
								return
							case "exec":
								var command struct{ Command string }
								if ssh.Unmarshal(req.Payload, &command) != nil {
									req.Reply(false, nil)
									continue
								}
								req.Reply(true, nil)
								switch command.Command {
								case "slow":
									<-done
									return
								case "large":
									io.WriteString(ch, strings.Repeat("x", 64*1024))
								default:
									data, _ := io.ReadAll(ch)
									io.WriteString(ch, "out:"+string(data))
									io.WriteString(ch.Stderr(), "err")
								}
								ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{7}))
								return
							default:
								req.Reply(false, nil)
							}
						}
					}()
				}
				sessions.Wait()
			}()
		}
	}()
	t.Cleanup(func() {
		listener.Close()
		mu.Lock()
		for c := range connections {
			c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	hosts := filepath.Join(t.TempDir(), "known_hosts")
	if err = os.WriteFile(hosts, []byte(knownhosts.Line([]string{knownhosts.Normalize(listener.Addr().String())}, signer.PublicKey())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return &sshFixture{address: listener.Addr().String(), fingerprint: ssh.FingerprintSHA256(signer.PublicKey()), key: string(pem.EncodeToMemory(block)), encrypted: string(pem.EncodeToMemory(encrypted)), hosts: hosts, dir: dir}
}
func (f *sshFixture) globals() map[string]Value {
	return map[string]Value{"address": String(f.address), "fingerprint": String(f.fingerprint), "key": String(f.key), "encrypted": String(f.encrypted), "hosts": String(f.hosts), "remote": String(f.dir)}
}

func TestSSHAuthenticationAndCommands(t *testing.T) {
	f := newSSHFixture(t)
	s := networkSession(t, f.globals())
	since := time.Now().UnixMilli()
	got := networkEval(t, s, `import "go/golang.org/x/crypto/ssh";
$c=ssh::Dial($address,"tester",array("password"=>"password","host_key_sha256"=>$fingerprint));
$r=ssh::Exec($c,"echo",array("stdin"=>"a\x00b","env"=>array("X"=>"value")));ssh::Close($c);return $r;`)
	assertUpdatedResponse(t, got, "out:a\x00b", since)
	stdout, _ := got.A.Get(String("stdout"))
	stderr, _ := got.A.Get(String("stderr"))
	status, _ := got.A.Get(String("exit_status"))
	if stdout.S != "out:a\x00b" || stderr.S != "err" || status.I != 7 {
		t.Fatalf("command result %+v", got)
	}
	for _, source := range []string{
		`$c=ssh_connect($address,"tester",array("private_key"=>$key,"known_hosts"=>$hosts));ssh_close($c);`,
		`$c=ssh_connect($address,"tester",array("private_key"=>$encrypted,"passphrase"=>"passphrase","host_key_sha256"=>$fingerprint));ssh_close($c);`,
	} {
		networkEval(t, s, source)
	}
	assertNetworkError(t, s, `ssh_connect($address,"tester",array("password"=>"password","host_key_sha256"=>"SHA256:wrong"));`, "fingerprint mismatch")
	assertNetworkError(t, s, `ssh_connect($address,"tester",array("password"=>"wrong","known_hosts"=>$hosts));`, "authenticate")
	assertNetworkError(t, s, `ssh_connect($address,"tester",array("private_key"=>$encrypted,"passphrase"=>"wrong","known_hosts"=>$hosts));`, "decrypt")
	// A connection with an excessive command output must not hang indefinitely.
	networkEval(t, s, `$c=ssh_connect($address,"tester",array("password"=>"password","known_hosts"=>$hosts));`)
	assertNetworkError(t, s, `ssh_exec($c,"large",array("max_bytes"=>10));`, "max_bytes")
	assertNetworkError(t, s, `ssh_exec($c,"echo");`, "closed")
	networkEval(t, s, `$c=ssh_connect($address,"tester",array("password"=>"password","known_hosts"=>$hosts));`)
	start := time.Now()
	assertNetworkError(t, s, `ssh_exec($c,"slow",array("timeout_ms"=>30));`, "deadline")
	if time.Since(start) > time.Second {
		t.Fatal("SSH timeout did not interrupt remote session")
	}
}

func TestSFTPTransfersAndOperations(t *testing.T) {
	f := newSSHFixture(t)
	globals := f.globals()
	dir := t.TempDir()
	upload, download := filepath.Join(dir, "upload"), filepath.Join(dir, "download")
	data := bytes.Repeat([]byte{'a', 0, 255}, 50000)
	if err := os.WriteFile(upload, data, 0600); err != nil {
		t.Fatal(err)
	}
	globals["upload"], globals["download"] = String(upload), String(download)
	s := networkSession(t, globals)
	got := networkEval(t, s, `import "go/github.com/pkg/sftp";
$c=ssh_connect($address,"tester",array("private_key"=>$key,"known_hosts"=>$hosts));$s=sftp::NewClient($c);
sftp::Mkdir($s,"dir");sftp::WriteFile($s,"dir/data","a\x00b");$bytes=sftp::ReadFile($s,"dir/data");
sftp::Rename($s,"dir/data","dir/renamed");$list=sftp::ReadDir($s,"dir");$stat=sftp::Stat($s,"dir/renamed");
$up=sftp::Upload($s,$upload,"dir/upload");$down=sftp::Download($s,"dir/upload",$download);
sftp::Remove($s,"dir/renamed");sftp::Remove($s,"dir/upload");sftp::RemoveDirectory($s,"dir");sftp::Close($s);
$r=ssh_exec($c,"echo");ssh_close($c);return array($bytes,$list[0]["name"],$stat["size"],$up,$down,$r["exit_status"]);`)
	entries := got.A.Entries
	if entries[0].Value.S != "a\x00b" || entries[1].Value.S != "renamed" || entries[2].Value.I != 3 || entries[3].Value.I != int64(len(data)) || entries[4].Value.I != int64(len(data)) || entries[5].Value.I != 7 {
		t.Fatal(got)
	}
	result, err := os.ReadFile(download)
	if err != nil || !bytes.Equal(result, data) {
		t.Fatalf("SFTP download mismatch %v", err)
	}
	networkEval(t, s, `$c=ssh_connect($address,"tester",array("password"=>"password","known_hosts"=>$hosts));$s=sftp_connect($c);sftp_write($s,"large","1234567890");`)
	assertNetworkError(t, s, `sftp_read($s,"large",3);`, "max_bytes")
	assertNetworkError(t, s, `sftp_download($s,"missing",$download);`, "does not exist")
	result, err = os.ReadFile(download)
	if err != nil || !bytes.Equal(result, data) {
		t.Fatal("failed download changed destination")
	}
	networkEval(t, s, `ssh_close($c);`)
	assertNetworkError(t, s, `sftp_list($s,".");`, "closed")
}

func TestSSHHandshakeTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		c, e := listener.Accept()
		if e == nil {
			defer c.Close()
			io.Copy(io.Discard, c)
		}
	}()
	s := networkSession(t, map[string]Value{"address": String(listener.Addr().String())})
	_, err = s.Eval(`ssh_connect($address,"tester",array("password"=>"password","host_key_sha256"=>"SHA256:unused","timeout_ms"=>30));`)
	// The socket deadline and context timer may win in either order.
	if err == nil || (!strings.Contains(err.Error(), "deadline") && !strings.Contains(err.Error(), "timeout")) {
		t.Fatalf("expected handshake timeout, got %v", err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("handshake left connection open")
	}
}
