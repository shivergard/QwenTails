package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestServerWebSockets(t *testing.T) {
	handler := fixtureServer(t, map[string]string{
		"echo.php": `<?php header("X-Test: websocket");$s=websocket_accept();while(($m=websocket_receive($s))!==false){websocket_send($s,$m["data"],$m["type"]=="binary");}websocket_close($s);`,
		"bad.php":  `<?php echo "before";websocket_accept();`,
	}, "")
	server := httptest.NewServer(handler)
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	conn, response, err := websocket.DefaultDialer.Dial(url+"/echo.php", http.Header{"Origin": {server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if response.Header.Get("X-Test") != "websocket" {
		t.Fatal(response.Header)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err = conn.WriteControl(websocket.PingMessage, []byte("ping"), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []int{websocket.TextMessage, websocket.BinaryMessage} {
		data := strings.Repeat("hello ", 3000)
		if kind == websocket.BinaryMessage {
			data = string([]byte{0, 255, 1})
		}
		writer, err := conn.NextWriter(kind)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = writer.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
		if err = writer.Close(); err != nil {
			t.Fatal(err)
		}
		gotKind, got, err := conn.ReadMessage()
		if err != nil || gotKind != kind || string(got) != data {
			t.Fatalf("kind %d, size %d, error %v", gotKind, len(got), err)
		}
	}
	_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1000, "done"), time.Now().Add(time.Second))
	if _, _, err = conn.ReadMessage(); !websocket.IsCloseError(err, 1000) {
		t.Fatalf("close: %v", err)
	}
	_, response, err = websocket.DefaultDialer.Dial(url+"/echo.php", http.Header{"Origin": {"https://other.example"}})
	if err == nil || response.StatusCode != 403 {
		t.Fatalf("origin accepted: %v %#v", err, response)
	}
	response.Body.Close()
	_, response, err = websocket.DefaultDialer.Dial(url+"/bad.php", nil)
	if err == nil || response.StatusCode != 500 {
		t.Fatalf("prior output accepted: %v %#v", err, response)
	}
	response.Body.Close()
}

func TestServerWebSocketRouterAndShutdown(t *testing.T) {
	handler := fixtureServer(t, map[string]string{"router.php": `<?php $s=websocket_accept();websocket_send($s,"ready");websocket_receive($s);return false;`}, "router.php")
	server := httptest.NewServer(handler)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/route", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil || string(data) != "ready" {
		t.Fatalf("%q %v", data, err)
	}
	handler.Close()
	if _, _, err = conn.ReadMessage(); err == nil {
		t.Fatal("shutdown left socket open")
	}
}

func TestServerWebSocketOutlivesHTTPTimeout(t *testing.T) {
	if testing.Short() {
		t.Skip("11-second connection lifetime check")
	}
	handler := fixtureServer(t, map[string]string{"echo.php": `<?php $s=websocket_accept();$m=websocket_receive($s);websocket_send($s,$m["data"]);websocket_close($s);`}, "")
	server := httptest.NewServer(handler)
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/echo.php", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	time.Sleep(11 * time.Second)
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err = conn.WriteMessage(websocket.TextMessage, []byte("still connected")); err != nil {
		t.Fatal(err)
	}
	_, data, err := conn.ReadMessage()
	if err != nil || string(data) != "still connected" {
		t.Fatalf("%q %v", data, err)
	}
}
