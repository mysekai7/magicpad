package main

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func twoFingerFrame(g *GestureEngine, x0, x1 int) {
	frame(g, 0, 1, x0, 400)
	frame(g, 1, 2, x1, 400)
	syncFrame(g)
}

func TestTwoFingerHoldSelectStartsAfterMovementAndSkipsScrollContinuation(t *testing.T) {
	g, r, c := newTestEngine()
	stats := NewStatsTracker(nil)
	g.SetStatsTracker(stats)
	twoFingerFrame(g, 400, 500)
	c.Advance(210 * time.Millisecond)
	twoFingerFrame(g, 420, 520)
	if len(r.m) == 0 || r.m[0].Type != "scrollStart" || !r.m[0].Hold {
		t.Fatalf("messages=%+v", r.m)
	}
	lift(g, 0)
	lift(g, 1)
	if !g.lastScrollEnd.IsZero() {
		t.Fatalf("hold selection should not set lastScrollEnd: %v", g.lastScrollEnd)
	}
	if !strings.Contains(stats.Summary(), "hold_select:1") {
		t.Fatalf("stats=%s", stats.Summary())
	}
}

func TestTwoFingerImmediateSlideOmitsHold(t *testing.T) {
	g, r, c := newTestEngine()
	twoFingerFrame(g, 400, 500)
	c.Advance(100 * time.Millisecond)
	twoFingerFrame(g, 420, 520)
	if len(r.m) == 0 || r.m[0].Type != "scrollStart" || r.m[0].Hold {
		t.Fatalf("messages=%+v", r.m)
	}
}

func TestStationaryTwoFingerLiftRemainsRightClick(t *testing.T) {
	g, r, c := newTestEngine()
	twoFingerFrame(g, 400, 500)
	c.Advance(250 * time.Millisecond)
	lift(g, 0)
	lift(g, 1)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "right" {
		t.Fatalf("messages=%+v", r.m)
	}
}

func TestTwoFingerRebaseStartsFreshHoldClock(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(150 * time.Millisecond)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(10 * time.Millisecond)
	twoFingerFrame(g, 420, 520)
	if len(r.m) == 0 || r.m[0].Type != "scrollStart" || r.m[0].Hold {
		t.Fatalf("immediate rebase messages=%+v", r.m)
	}

	g.Reset()
	r.m = nil
	c.Advance(500 * time.Millisecond)
	frame(g, 0, 3, 400, 400)
	syncFrame(g)
	c.Advance(150 * time.Millisecond)
	frame(g, 1, 4, 500, 400)
	syncFrame(g)
	c.Advance(210 * time.Millisecond)
	twoFingerFrame(g, 420, 520)
	if len(r.m) == 0 || r.m[0].Type != "scrollStart" || !r.m[0].Hold {
		t.Fatalf("held rebase messages=%+v", r.m)
	}
}

func TestTwoFingerHoldWallClockRollbackDoesNotArm(t *testing.T) {
	g, r, c := newTestEngine()
	twoFingerFrame(g, 400, 500)
	c.t = c.t.Add(-time.Second)
	twoFingerFrame(g, 420, 520)
	if len(r.m) == 0 || r.m[0].Type != "scrollStart" || r.m[0].Hold {
		t.Fatalf("messages=%+v", r.m)
	}
}

func TestTwoFingerPinchCancelsHoldCandidate(t *testing.T) {
	g, r, c := newTestEngine()
	twoFingerFrame(g, 400, 500)
	c.Advance(250 * time.Millisecond)
	frame(g, 0, 1, 300, 400)
	frame(g, 1, 2, 600, 400)
	syncFrame(g)
	if len(r.m) != 1 || r.m[0].Type != "gesture" {
		t.Fatalf("pinch messages=%+v", r.m)
	}
}

func TestWSClientScrollStartHoldEncoding(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()
	c := &WSClient{conn: clientConn}
	done := make(chan []string, 1)
	go func() {
		var payloads []string
		reader := bufio.NewReader(serverConn)
		for i := 0; i < 2; i++ {
			_, payload, err := readWSFrame(reader)
			if err == nil {
				payloads = append(payloads, string(payload))
			}
		}
		done <- payloads
	}()
	if err := c.Send(Message{Type: "scrollStart"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(Message{Type: "scrollStart", Hold: true}); err != nil {
		t.Fatal(err)
	}
	payloads := <-done
	if len(payloads) != 2 {
		t.Fatalf("payloads=%v", payloads)
	}
	var normal, held map[string]any
	if err := json.Unmarshal([]byte(payloads[0]), &normal); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(payloads[1]), &held); err != nil {
		t.Fatal(err)
	}
	if _, ok := normal["hold"]; ok {
		t.Fatalf("normal payload=%s", payloads[0])
	}
	if held["hold"] != true {
		t.Fatalf("held payload=%s", payloads[1])
	}
}
