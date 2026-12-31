package main

import (
	"testing"
	"time"
)

func TestTwoFingerScrollPreservesVerticalTiltAndLateralCurve(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 402, 420)
	frame(g, 1, 2, 502, 420)
	syncFrame(g)
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX == 0 || got.DY == 0 {
		t.Fatalf("tilted scroll=%+v, want full 2D delta", got)
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 438, 420)
	frame(g, 1, 2, 538, 420)
	syncFrame(g)
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX <= 0 || got.DY != 0 {
		t.Fatalf("curved scroll=%+v, want full 2D delta", got)
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 439, 420)
	frame(g, 1, 2, 539, 420)
	syncFrame(g)
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX <= 0 || got.DY != 0 {
		t.Fatalf("continued curved scroll=%+v, want full 2D delta", got)
	}
}

func TestTwoFingerScrollPreservesHorizontalTiltAndVerticalCurve(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 420, 402)
	frame(g, 1, 2, 520, 402)
	syncFrame(g)
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX == 0 || got.DY == 0 {
		t.Fatalf("tilted scroll=%+v, want full 2D delta", got)
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 420, 438)
	frame(g, 1, 2, 520, 438)
	syncFrame(g)
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX != 0 || got.DY <= 0 {
		t.Fatalf("curved scroll=%+v, want full 2D delta", got)
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 420, 439)
	frame(g, 1, 2, 520, 439)
	syncFrame(g)
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX != 0 || got.DY <= 0 {
		t.Fatalf("continued curved scroll=%+v, want full 2D delta", got)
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
