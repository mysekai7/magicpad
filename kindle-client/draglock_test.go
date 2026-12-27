package main

import (
	"testing"
	"time"
)

func TestDragLockZeroDelaySingleTapAndDoubleTapThenSlide(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDragLock(true)

	// Tap 1 -> MUST emit single click IMMEDIATELY (0ms latency!)
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "left" || r.m[0].Count != 1 {
		t.Fatalf("expected immediate 0ms left click on tap 1, got %+v", r.m)
	}

	// Tap 2 at same spot within 130ms -> arms drag-lock without emitting a 2nd click yet
	r.m = nil
	c.Advance(130 * time.Millisecond)
	frame(g, 0, 2, 405, 402)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 0 {
		t.Fatalf("expected tap 2 to arm drag-lock without emitting click, got %+v", r.m)
	}

	// User puts finger down within 200ms and slides -> explicit clickState=1 dragStart + precision dragMove!
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 3, 450, 450)
	syncFrame(g)
	c.Advance(40 * time.Millisecond)
	frame(g, 0, 3, 500, 450)
	syncFrame(g)
	lift(g, 0)
	if len(r.m) != 2 || r.m[0].Type != "dragStart" || r.m[0].ClickState != 1 || r.m[1].Type != "dragMove" {
		t.Fatalf("expected dragStart(clickState=1)+dragMove while locked, got %+v", r.m)
	}

	// User puts 1 finger down again to refine selection (past 75ms probe) -> another dragMove!
	r.m = nil
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 4, 480, 450)
	syncFrame(g)
	c.Advance(80 * time.Millisecond)
	frame(g, 0, 4, 510, 450)
	syncFrame(g)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "dragMove" {
		t.Fatalf("expected second stroke dragMove while locked after probe, got %+v", r.m)
	}

	// User taps once -> cleanly releases dragEnd ONLY (no stray click to deselect text!)
	r.m = nil
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 5, 480, 450)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "dragEnd" {
		t.Fatalf("expected single dragEnd on release tap, got %+v", r.m)
	}
}

func TestDragLockPreservesDoubleAndTripleClicks(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDragLock(true)

	// Double tap + idle 500ms -> tap 1 click(1) immediate, then flush click(2)
	frame(g, 0, 2, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Count != 1 {
		t.Fatalf("tap 1 should fire immediately: %+v", r.m)
	}
	r.m = nil
	c.Advance(100 * time.Millisecond)
	frame(g, 0, 3, 402, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	lift(g, 0)
	c.Advance(500 * time.Millisecond)
	g.CheckTimers()
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Count != 2 {
		t.Fatalf("double tap idle should emit count=2 click: %+v", r.m)
	}

	// Triple tap -> tap 1 immediate click(1), tap 2 arms, tap 3 emits click(3)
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
	if len(r.m) != 2 || r.m[0].Count != 1 || r.m[1].Type != "click" || r.m[1].Count != 3 {
		t.Fatalf("triple tap should emit immediate count=1 then count=3 click: %+v", r.m)
	}
}

func TestDragLockTapThenSlideAtSameSpotNeverDrags(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDragLock(true)

	// Tap 1 at (300, 300) -> immediate click
	frame(g, 0, 1, 300, 300)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	// 100ms later, slide from SAME spot (305, 300) -> normal move, NEVER drag!
	c.Advance(100 * time.Millisecond)
	frame(g, 0, 2, 305, 300)
	syncFrame(g)
	c.Advance(40 * time.Millisecond)
	frame(g, 0, 2, 370, 300)
	syncFrame(g)
	lift(g, 0)
	if len(r.m) < 2 || r.m[0].Type != "click" || r.m[1].Type != "move" {
		t.Fatalf("expected click then move, got %+v", r.m)
	}
	for _, m := range r.m {
		if m.Type == "dragStart" || m.Type == "dragMove" {
			t.Fatalf("Tap 1 + slide must never trigger drag: %+v", r.m)
		}
	}
}

func TestDragLockStaggeredTwoFingerRightClickNeverMovesCursor(t *testing.T) {
	// Run multiple iterations to defeat Go randomized map iteration.
	for iter := 0; iter < 20; iter++ {
		g, r, c := newTestEngine()
		g.SetDragLock(true)

		// Enter dragLocked via Tap 1 + Tap 2 + Slide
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
		c.Advance(40 * time.Millisecond)
		frame(g, 0, 3, 450, 400)
		syncFrame(g)
		lift(g, 0)
		r.m = nil

		// Now dragLocked == true!
		// Finger 1 lands, shifts >8px on next frame (20ms), Finger 2 lands on frame 3 (40ms),
		// then fingers lift on DIFFERENT frames (alternating lift order across iterations).
		c.Advance(150 * time.Millisecond)
		frame(g, 0, 10, 400, 400)
		syncFrame(g)
		c.Advance(20 * time.Millisecond)
		frame(g, 0, 10, 412, 402) // >8px shift within 75ms probe!
		syncFrame(g)
		c.Advance(20 * time.Millisecond)
		frame(g, 1, 11, 560, 410) // 2nd finger lands 150px away!
		syncFrame(g)
		c.Advance(40 * time.Millisecond)
		if iter%2 == 0 {
			lift(g, 0)
			c.Advance(20 * time.Millisecond)
			lift(g, 1)
		} else {
			lift(g, 1)
			c.Advance(20 * time.Millisecond)
			lift(g, 0)
		}

		if len(r.m) != 2 || r.m[0].Type != "dragEnd" || r.m[1].Type != "click" || r.m[1].Button != "right" {
			t.Fatalf("iter %d: expected [dragEnd, right-click] with ZERO cursor movement, got %+v", iter, r.m)
		}
	}
}

func TestStaggeredTwoFingerRightClickOutsideDragLockNeverTeleportsCursor(t *testing.T) {
	for iter := 0; iter < 20; iter++ {
		g, r, c := newTestEngine()
		g.SetDragLock(true)

		// Finger 1 lands, shifts 6px (within 35ms grace), Finger 2 lands 180px away at 25ms, staggered lift.
		frame(g, 0, 1, 400, 400)
		syncFrame(g)
		c.Advance(15 * time.Millisecond)
		frame(g, 0, 1, 406, 402)
		syncFrame(g)
		c.Advance(15 * time.Millisecond)
		frame(g, 1, 2, 580, 420)
		syncFrame(g)
		c.Advance(40 * time.Millisecond)
		if iter%2 == 0 {
			lift(g, 0)
			c.Advance(20 * time.Millisecond)
			lift(g, 1)
		} else {
			lift(g, 1)
			c.Advance(20 * time.Millisecond)
			lift(g, 0)
		}

		if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "right" {
			t.Fatalf("iter %d: expected single right-click with zero move, got %+v", iter, r.m)
		}
	}
}

func TestStaggeredTwoFingerRightClickRebasesEarlyMoveWithin80ms(t *testing.T) {
	for iter := 0; iter < 10; iter++ {
		g, r, c := newTestEngine()
		g.SetDragLock(true)

		// Finger 1 lands, shifts 12px at 20ms (enters early move), then Finger 2 lands at 45ms (< 80ms)
		frame(g, 0, 1, 400, 400)
		syncFrame(g)
		c.Advance(20 * time.Millisecond)
		frame(g, 0, 1, 412, 400)
		syncFrame(g)
		c.Advance(25 * time.Millisecond)
		frame(g, 1, 2, 580, 420)
		syncFrame(g)
		c.Advance(40 * time.Millisecond)
		if iter%2 == 0 {
			lift(g, 0)
			c.Advance(20 * time.Millisecond)
			lift(g, 1)
		} else {
			lift(g, 1)
			c.Advance(20 * time.Millisecond)
			lift(g, 0)
		}

		if len(r.m) == 0 || r.m[len(r.m)-1].Type != "click" || r.m[len(r.m)-1].Button != "right" {
			t.Fatalf("iter %d: expected rebased right-click, got %+v", iter, r.m)
		}
		for _, m := range r.m {
			if m.Type == "move" && (m.DX > 30 || m.DX < -30 || m.DY > 30 || m.DY < -30) {
				t.Fatalf("iter %d: detected cursor teleport on staggered lift: %+v", iter, r.m)
			}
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
	c.Advance(40 * time.Millisecond)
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
