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

func TestParseTargetsAndLabels(t *testing.T) {
	targets := ParseTargets("192.168.15.201:8765, 192.168.0.10, 192.168.15.201:8765", 8765)
	if len(targets) != 2 {
		t.Fatalf("got %+v, want 2 unique targets", targets)
	}
	if targets[0].Label != "USB" || targets[0].Addr() != "192.168.15.201:8765" {
		t.Fatalf("unexpected primary target: %+v", targets[0])
	}
	if targets[1].Label != "WIFI" || targets[1].Addr() != "192.168.0.10:8765" {
		t.Fatalf("unexpected secondary target: %+v", targets[1])
	}
}

func TestWSClientFallsBackToSecondaryTarget(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		_, _, _ = readWSFrame(brw.Reader)
		serverFrame(brw, 1, []byte(`{"v":1,"type":"authOk","accessibilityGranted":true,"hostName":"test"}`))
		brw.Flush()
		conn.Close()
	}))
	defer srv.Close()

	// Allocate an immediately closed port as unreachable primary target
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := ln.Addr().String()
	ln.Close()

	liveAddr := strings.TrimPrefix(srv.URL, "http://")
	c := NewWSClient(deadAddr+","+liveAddr, 8765, "secret")
	if err := c.Connect(); err != nil {
		t.Fatalf("expected fallback connect to succeed: %v", err)
	}
	if got := c.ActiveTarget().Addr(); got != liveAddr {
		t.Fatalf("active=%s, want %s", got, liveAddr)
	}
	c.Close()
}

func TestWSClientSendDragStartClickStateSerialization(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	c := &WSClient{conn: clientConn}
	done := make(chan []string, 1)
	go func() {
		var out []string
		for i := 0; i < 2; i++ {
			_, payload, err := readWSFrame(serverConn)
			if err == nil {
				out = append(out, string(payload))
			}
		}
		done <- out
	}()

	if err := c.Send(Message{Type: "dragStart", Button: "left", ClickState: 1}); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Message{Type: "dragStart", Button: "left"}); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if len(got) != 2 {
		t.Fatalf("got %d payloads, want 2: %+v", len(got), got)
	}
	if !strings.Contains(got[0], `"clickState":1`) {
		t.Fatalf("expected clickState:1 in first payload, got %s", got[0])
	}
	if strings.Contains(got[1], `"clickState"`) {
		t.Fatalf("expected no clickState in second payload, got %s", got[1])
	}
}

func TestWSClientReadLoopDeliversTelemetryInOrder(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	c := &WSClient{
		conn:   clientConn,
		reader: bufio.NewReader(clientConn),
	}
	var received []Telemetry
	c.SetTelemetryCallback(func(tel Telemetry) {
		received = append(received, tel)
	})

	go func() {
		f1 := `{"v":1,"type":"telemetry","system":{"cpuPercent":25,"memPercent":82,"memUsedGB":13.1,"memTotalGB":16.0,"swapUsedGB":6.5,"diskPercent":91,"diskFreeGB":46.0},"t3":{"available":true,"runningThreads":1,"waitingThreads":0,"failedThreads":0,"quotas":[{"label":"WK","remainingPercent":4}],"todayCostUsd":25.2,"topModels":[{"name":"NEON","totalTokens":70900000,"costUsd":22.27}]}}`
		f2 := `{"v":1,"type":"telemetry","system":{"cpuPercent":55,"memPercent":84,"memUsedGB":13.4,"memTotalGB":16.0,"swapUsedGB":6.5,"diskPercent":91,"diskFreeGB":46.0}}`
		serverFrame(serverConn, 1, []byte(f1))
		serverFrame(serverConn, 1, []byte(f2))
		serverFrame(serverConn, 8, nil)
	}()

	_ = c.ReadLoop()
	if len(received) != 2 {
		t.Fatalf("got %d telemetry messages, want 2: %+v", len(received), received)
	}
	if received[0].System.CPUPercent != 25 || received[0].T3 == nil || received[0].T3.Quotas[0].RemainingPercent != 4 {
		t.Fatalf("unexpected first telemetry: %+v", received[0])
	}
	if received[1].System.CPUPercent != 55 || received[1].T3 != nil {
		t.Fatalf("unexpected second telemetry: %+v", received[1])
	}
}

func TestWSClientUSBGateSkipsOfflineUSBOnly(t *testing.T) {
	c := NewWSClient("192.168.15.201", 8765, "tok")
	c.SetUSBOnlineFunc(func() bool { return false })
	err := c.Connect()
	if err == nil || err.Error() != "usb offline" {
		t.Fatalf("expected usb offline error without dialing, got %v", err)
	}
}

func TestWSClientTriggerReconnectKeepsPrimaryAndDropsFallback(t *testing.T) {
	c1, s1 := net.Pipe()
	defer c1.Close()
	defer s1.Close()
	c := NewWSClient("192.168.15.201,10.0.0.2", 8765, "tok")
	c.conn = c1
	c.activeIdx = 0
	c.TriggerReconnect()
	if c.conn == nil {
		t.Fatalf("TriggerReconnect should keep active primary USB connection")
	}

	c2, s2 := net.Pipe()
	defer c2.Close()
	defer s2.Close()
	c.conn = c2
	c.activeIdx = 1
	c.TriggerReconnect()
	if c.conn != nil {
		t.Fatalf("TriggerReconnect should drop fallback Wi-Fi connection")
	}
}

func TestWSClientSetSuspendedRejectsInFlightConnect(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		br := bufio.NewReader(conn)
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		key := req.Header.Get("Sec-WebSocket-Key")
		sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+accept+"\r\n\r\n")
		time.Sleep(50 * time.Millisecond)
	}()

	addr := ln.Addr().(*net.TCPAddr)
	c := NewWSClient("127.0.0.1", addr.Port, "tok")
	c.SetSuspended(true)
	if err := c.connectTarget(0, c.targets[0]); err == nil || !strings.Contains(err.Error(), "suspended") {
		t.Fatalf("expected suspended error, got %v", err)
	}
}
