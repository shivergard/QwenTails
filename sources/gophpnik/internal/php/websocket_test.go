package php

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestWebSocketClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test") != "present" {
			http.Error(w, "header missing", 400)
			return
		}
		u := websocket.Upgrader{}
		c, err := u.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			kind, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if err = c.WriteMessage(kind, data); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	source := fmt.Sprintf(`$s=websocket_connect(%q,array("X-Test"=>"present"));
$t=go_spawn(function($s){websocket_send($s,"hello");return websocket_receive($s,1000);},$s);
$r=go_await($t);echo $r["type"],":",$r["data"],":";
websocket_send($s,chr(0).chr(255),true);$r=websocket_receive($s,1000);
echo $r["type"],":",base64_encode($r["data"]),":",gettype($s),":",$s===$s;
websocket_close($s);websocket_close($s);`, url)
	got, _, err := executeTest(t, source)
	if err != nil || got != "text:hello:binary:AP8=:object:1" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestWebSocketCancellationAndTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := websocket.Upgrader{}
		c, err := u.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_, _, _ = c.ReadMessage()
	}))
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	for _, mode := range []string{"context", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			read := `websocket_receive($s);`
			if mode == "timeout" {
				read = `websocket_receive($s,10);`
			}
			p, err := Compile(fmt.Sprintf(`$s=websocket_connect(%q);`, url)+read, "cancel-ws.php", true)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			started := time.Now()
			_, err = Run(p, Options{Context: ctx, Stdout: io.Discard})
			if err == nil || time.Since(started) > time.Second {
				t.Fatalf("read did not stop: %v", err)
			}
		})
	}
	for _, source := range []string{`websocket_accept();`, `websocket_connect("http://localhost/");`, `websocket_receive(1);`, `websocket_send(1,"x");`} {
		if _, _, err := executeTest(t, source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
}

func TestWebSocketMessageLimitAndUTF8(t *testing.T) {
	for _, data := range [][]byte{[]byte{255}, []byte(strings.Repeat("a", websocketMessageLimit+1))} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := websocket.Upgrader{}
			c, err := u.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer c.Close()
			_ = c.WriteMessage(websocket.TextMessage, data)
		}))
		url := "ws" + strings.TrimPrefix(server.URL, "http")
		_, _, err := executeTest(t, fmt.Sprintf(`$s=websocket_connect(%q);websocket_receive($s,1000);`, url))
		server.Close()
		if err == nil {
			t.Fatal("invalid/oversized message accepted")
		}
	}
}
