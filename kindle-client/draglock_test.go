package main

import (
	"testing"
	"time"
)

func TestDragLockDoubleTapThenSlideThenTapToRelease(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDragLock(true)

	// Tap 1
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	// No immediate click yet (buffered for 220ms)
	if len(r.m) != 0 {
		t.Fatalf("expected tap 1 to be buffered, got %+v", r.m)
	}

	// Tap 2 at same spot within 130ms -> arms drag-lock (NO click sent!)
	c.Advance(130 * time.Millisecond)
	frame(g, 0, 2, 405, 402)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 0 {
		t.Fatalf("expected tap 2 to arm drag-lock without sending click, got %+v", r.m)
	}

	// User puts finger down within 250ms and slides -> clean dragStart (clickState=1) + precision dragMove!
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 3, 450, 450)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 3, 500, 450)
	syncFrame(g)
	lift(g, 0)
	// Must have dragStart + dragMove, and NO dragEnd yet (locked so user can refine!)
	if len(r.m) != 2 || r.m[0].Type != "dragStart" || r.m[1].Type != "dragMove" {
		t.Fatalf("expected dragStart+dragMove while locked, got %+v", r.m)
	}

	// User puts finger down again to adjust selection -> another dragMove!
	r.m = nil
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 4, 480, 450)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 4, 510, 450)
	syncFrame(g)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "dragMove" {
		t.Fatalf("expected second stroke dragMove while locked, got %+v", r.m)
	}

	// User taps once -> cleanly releases dragEnd ONLY (no stray click to deselect text!)
	r.m = nil
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 5, 480, 450)
	syncFrame(g)
	c.Advance(70 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "dragEnd" {
		t.Fatalf("expected single dragEnd on release tap, got %+v", r.m)
	}
}

func TestDragLockPreservesSingleDoubleAndTripleClicks(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDragLock(true)

	// Single tap + wait 250ms -> single click
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	c.Advance(250 * time.Millisecond)
	g.CheckTimers()
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Count != 1 {
		t.Fatalf("single tap failed: %+v", r.m)
	}

	// Double tap + idle 600ms -> native double-click (opens folders/icons)
	r.m = nil
	c.Advance(500 * time.Millisecond)
	frame(g, 0, 2, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	lift(g, 0)
	c.Advance(100 * time.Millisecond)
	frame(g, 0, 3, 402, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	lift(g, 0)
	c.Advance(600 * time.Millisecond)
	g.CheckTimers()
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Count != 2 {
		t.Fatalf("double tap idle should emit count=2 click: %+v", r.m)
	}

	// Triple tap -> native triple-click
	r.m = nil
	c.Advance(500 * time.Millisecond)
	for i := 0; i < 3; i++ {
		frame(g, 0, 10+i, 400, 400)
		syncFrame(g)
		c.Advance(50 * time.Millisecond)
		lift(g, 0)
		if i < 2 {
			c.Advance(80 * time.Millisecond)
		}
	}
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Count != 3 {
		t.Fatalf("triple tap should emit count=3 click: %+v", r.m)
	}
}

func TestDragLockTapThenMoveElsewhereNeverDrags(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDragLock(true)

	// Tap 1 at (300, 300)
	frame(g, 0, 1, 300, 300)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	// 100ms later, slide at (550, 300) -> flushes click 1 immediately + normal move!
	c.Advance(100 * time.Millisecond)
	frame(g, 0, 2, 550, 300)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 2, 620, 300)
	syncFrame(g)
	lift(g, 0)
	if len(r.m) < 2 || r.m[0].Type != "click" || r.m[1].Type != "move" {
		t.Fatalf("expected click then move, got %+v", r.m)
	}
	for _, m := range r.m {
		if m.Type == "dragStart" || m.Type == "dragMove" {
			t.Fatalf("unexpected drag: %+v", r.m)
		}
	}
}

func TestDragLockWatchdogAutoReleasesAfterIdle(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDragLock(true)
	// Tap 1 + Tap 2 + slide
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	lift(g, 0)
	c.Advance(100 * time.Millisecond)
	frame(g, 0, 2, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	lift(g, 0)
	c.Advance(100 * time.Millisecond)
	frame(g, 0, 3, 400, 400)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 3, 440, 400)
	syncFrame(g)
	lift(g, 0)
	r.m = nil
	// Idle 8.5s -> watchdog releases dragEnd automatically
	c.Advance(8500 * time.Millisecond)
	g.CheckTimers()
	if len(r.m) != 1 || r.m[0].Type != "dragEnd" {
		t.Fatalf("expected watchdog dragEnd, got %+v", r.m)
	}
}
