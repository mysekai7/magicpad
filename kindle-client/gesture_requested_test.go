package main

import (
	"math"
	"testing"
	"time"
)

func TestMicroMoveBreaksGraceAndIncludesAccumulatedDelta(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(5 * time.Millisecond)
	frame(g, 0, 1, 418, 400)
	syncFrame(g)
	if len(r.m) != 1 || r.m[0].Type != "move" || math.Abs(r.m[0].DX-18*g.scale) > 0.001 {
		t.Fatalf("messages=%+v, want accumulated 18px move", r.m)
	}
}

func TestSlightlyRolledTapStillClicks(t *testing.T) {
	g, r, c := newTestEngine()
	// 6px finger squish during an 85ms tap: cursor must NOT jitter and MUST click
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(40 * time.Millisecond)
	frame(g, 0, 1, 406, 400)
	syncFrame(g)
	c.Advance(45 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "left" {
		t.Fatalf("6px tap should cleanly click without moving, got: %+v", r.m)
	}

	// 16px leftward fingertip roll during a 100ms tap (e.g. closing browser tabs):
	// MUST NOT move the cursor before clicking!
	r.m = nil
	c.Advance(300 * time.Millisecond)
	frame(g, 0, 2, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 2, 384, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "left" {
		t.Fatalf("16px rolled tap must click with ZERO cursor drift, got: %+v", r.m)
	}
}

func TestSlowMicroAimingMovesAfterTapShield(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(170 * time.Millisecond)
	frame(g, 0, 1, 410, 400)
	syncFrame(g)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "move" || math.Abs(r.m[0].DX-10*g.scale) > 0.001 {
		t.Fatalf("expected 10px precision micro-move after 160ms without click, got: %+v", r.m)
	}
}

func TestVerticalScrollAxisLockAndLateralUnlock(t *testing.T) {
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
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || math.Abs(got.DX) > 0.001 {
		t.Fatalf("locked scroll=%+v", got)
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 432, 420)
	frame(g, 1, 2, 532, 420)
	syncFrame(g)
	if g.scrollLock != "free" {
		t.Fatalf("lock=%q after lateral unlock", g.scrollLock)
	}
	if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX <= 0 {
		t.Fatalf("unlocked scroll=%+v", got)
	}
}

func TestScrollTouchDownCancelsRecentMomentum(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 1, 400, 430)
	frame(g, 1, 2, 500, 430)
	syncFrame(g)
	lift(g, 0)
	lift(g, 1)
	cancelBefore := 0
	for _, m := range r.m {
		if m.Type == "cancel" {
			cancelBefore++
		}
	}
	c.Advance(100 * time.Millisecond)
	frame(g, 0, 3, 450, 450)
	syncFrame(g)
	cancelAfter := 0
	for _, m := range r.m {
		if m.Type == "cancel" {
			cancelAfter++
		}
	}
	if cancelAfter != cancelBefore+1 {
		t.Fatalf("messages=%+v, want one momentum cancel", r.m)
	}
}
