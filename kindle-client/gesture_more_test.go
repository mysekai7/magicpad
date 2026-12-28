package main

import (
	"testing"
	"time"
)

func TestTwoFingerScrollLateralUnlocksAtTwentyPixels(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 402, 420)
	frame(g, 1, 2, 502, 420)
	syncFrame(g)
	if g.scrollLock != "vertical" {
		t.Fatalf("lock=%q, messages=%+v", g.scrollLock, r.m)
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 423, 420)
	frame(g, 1, 2, 523, 420)
	syncFrame(g)
	if g.scrollLock != "free" {
		t.Fatalf("lock=%q after 21px lateral unlock", g.scrollLock)
	}
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX <= 0 {
		t.Fatalf("unlocked scroll=%+v", got)
	}
}

func TestThreeFingerTapRemainsMiddleClickWithoutSwipeMessages(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	frame(g, 2, 3, 600, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	lift(g, 0)
	lift(g, 1)
	lift(g, 2)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "middle" {
		t.Fatalf("messages=%+v", r.m)
	}
	for _, m := range r.m {
		if m.Type == "dragStart" || m.Type == "dragMove" {
			t.Fatalf("unexpected drag routing message=%+v", m)
		}
	}
	if r.m[0].Count != 1 {
		t.Fatalf("middle click count=%d", r.m[0].Count)
	}
}
