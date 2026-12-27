package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func serverFrame(w io.Writer, typ byte, p []byte) error {
	head := []byte{0x80 | typ}
	n := len(p)
	if n < 126 {
		head = append(head, byte(n))
	} else {
		head = append(head, 126, byte(n>>8), byte(n))
	}
	if _, e := w.Write(head); e != nil {
		return e
	}
	_, e := w.Write(p)
	return e
}
func TestWebSocketHandshakeAuthAndMaskedFrame(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" {
			t.Errorf("path=%s", r.URL.Path)
		}
		key := r.Header.Get("Sec-WebSocket-Key")
		h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Fatal("no hijack")
		}
		conn, brw, e := hj.Hijack()
		if e != nil {
			t.Fatal(e)
		}
		fmt.Fprintf(brw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(h[:]))
		brw.Flush()
		typ, p, e := readWSFrame(brw.Reader)
		if e != nil {
			t.Error(e)
			return
		}
		if typ != 1 {
			t.Errorf("type=%d", typ)
		}
		var msg map[string]any
		if json.Unmarshal(p, &msg) != nil || msg["type"] != "auth" || msg["token"] != "secret" {
			t.Errorf("auth=%s", p)
		}
		serverFrame(brw, 1, []byte(`{"v":1,"type":"authOk","accessibilityGranted":true,"hostName":"test"}`))
		brw.Flush()
		typ, p, e = readWSFrame(brw.Reader)
		if e == nil && typ == 1 {
			var ping map[string]any
			_ = json.Unmarshal(p, &ping)
		}
		conn.Close()
	}))
	defer srv.Close()
	host, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	var p int
	fmt.Sscanf(port, "%d", &p)
	c := NewWSClient(host, p, "secret")
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Message{Type: "move", DX: 1, DY: 2, DT: .1}); err != nil {
		t.Fatal(err)
	}
	c.Close()
}
func TestReadWSFrameMasked(t *testing.T) {
	b := []byte{0x81, 0x82, 1, 2, 3, 4, byte('h') ^ 1, byte('i') ^ 2}
	typ, p, e := readWSFrame(bufio.NewReader(strings.NewReader(string(b))))
	if e != nil || typ != 1 || string(p) != "hi" {
		t.Fatalf("%d %q %v", typ, p, e)
	}
}
func TestHeartbeatDoesNotPanic(t *testing.T) {
	c := NewWSClient("127.0.0.1", 1, "")
	stop := make(chan struct{})
	close(stop)
	done := make(chan struct{})
	go func() { c.Heartbeat(stop); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("heartbeat did not stop")
	}
}
