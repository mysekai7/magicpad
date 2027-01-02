package main

import (
	"math"
	"testing"
	"time"
)

func TestGestureNeedsTimerOnlyForActiveTimerWork(t *testing.T) {
	g := NewGestureEngine(nil)
	if g.NeedsTimer() {
		t.Fatal("idle engine needs timer")
	}
	g.armedDragLock = true
	if !g.NeedsTimer() {
		t.Fatal("armed drag lock needs timer")
	}
	g.armedDragLock = false
	g.dragLocked = true
	if !g.NeedsTimer() {
		t.Fatal("drag lock needs timer")
	}
	g.dragLocked = false
	g.physPrimary, g.physSecondary = true, true
	if !g.NeedsTimer() {
		t.Fatal("exit chord needs timer")
	}
	g.exitFired = true
	if g.NeedsTimer() {
		t.Fatal("fired exit chord should not need timer")
	}
}

func TestRotatedMoveUsesOrientedCoordinates(t *testing.T) {
	for _, tc := range []struct {
		rotate int
		rawX   int
		rawY   int
	}{
		{rotate: 90, rawX: 400, rawY: 400},
		{rotate: 270, rawX: 400, rawY: 600},
	} {
		g, r, c := newTestEngine()
		g.SetRotation(tc.rotate)
		frame(g, 0, 1, tc.rawX, tc.rawY)
		syncFrame(g)
		c.Advance(50 * time.Millisecond)
		deltaRawY := 40
		if tc.rotate == 270 {
			deltaRawY = -40
		}
		frame(g, 0, 1, tc.rawX, tc.rawY+deltaRawY)
		syncFrame(g)
		var got Message
		found := false
		for _, m := range r.m {
			if m.Type == "move" {
				got, found = m, true
			}
		}
		if !found {
			t.Fatalf("rotate=%d messages=%+v", tc.rotate, r.m)
		}
		if got.DX <= 0 || math.Abs(got.DY) > 0.001 {
			t.Fatalf("rotate=%d got oriented delta (%v,%v), want (+x,0)", tc.rotate, got.DX, got.DY)
		}
	}
}

func TestStaggeredTwoFingerLandingStartsScrollNotPinch(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(15 * time.Millisecond)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 1, 450, 400)
	frame(g, 1, 2, 550, 400)
	syncFrame(g)
	seenStart, seenMove, seenPinch := false, false, false
	for _, m := range r.m {
		switch m.Type {
		case "scrollStart":
			seenStart = true
		case "scrollMove":
			seenMove = true
		case "pinch":
			seenPinch = true
		}
	}
	if !seenStart || !seenMove || seenPinch {
		t.Fatalf("messages=%+v, want scrollStart+scrollMove and no pinch", r.m)
	}
}

func TestCooldownClearsBetweenScrollAndMove(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	frame(g, 0, 1, 450, 400)
	frame(g, 1, 2, 550, 400)
	syncFrame(g)
	lift(g, 0)
	lift(g, 1)
	if g.cooldown {
		t.Fatal("cooldown remained set after all fingers lifted")
	}
	before := len(r.m)
	c.Advance(60 * time.Millisecond)
	frame(g, 0, 3, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 3, 420, 400)
	syncFrame(g)
	for _, m := range r.m[before:] {
		if m.Type == "move" {
			t.Fatalf("post-scroll brush emitted move: %+v", r.m[before:])
		}
	}
}

func TestPhysicalQuickTapHasOnlyDragPairAndFingerLiftKeepsDragHeld(t *testing.T) {
	g, r, _ := newTestEngine()
	g.ProcessKeyEvent(InputEvent{Type: EV_KEY, Code: KEY_PAGEUP, Value: 1})
	if len(r.m) != 1 || r.m[0].Type != "dragStart" {
		t.Fatalf("press messages=%+v", r.m)
	}
	g.ProcessKeyEvent(InputEvent{Type: EV_KEY, Code: KEY_PAGEUP, Value: 0})
	if len(r.m) != 2 || r.m[1].Type != "dragEnd" {
		t.Fatalf("quick tap messages=%+v", r.m)
	}

	r.m = nil
	g.ProcessKeyEvent(InputEvent{Type: EV_KEY, Code: KEY_PAGEUP, Value: 1})
	frame(g, 0, 4, 400, 400)
	syncFrame(g)
	c := g.now.(*fakeClock)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 4, 430, 400)
	syncFrame(g)
	lift(g, 0)
	for _, m := range r.m {
		if m.Type == "dragEnd" {
			t.Fatalf("finger lift prematurely released physical drag: %+v", r.m)
		}
	}
	g.ProcessKeyEvent(InputEvent{Type: EV_KEY, Code: KEY_PAGEUP, Value: 0})
	if r.m[len(r.m)-1].Type != "dragEnd" {
		t.Fatalf("button release messages=%+v", r.m)
	}
}

func TestSynDroppedCancelsAndClearsSlots(t *testing.T) {
	g, r, _ := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	g.ProcessEvent(InputEvent{Type: EV_SYN, Code: SYN_DROPPED})
	if len(g.slots) != 0 || g.active {
		t.Fatalf("state after SYN_DROPPED: active=%v slots=%v", g.active, g.slots)
	}
	if len(r.m) != 1 || r.m[0].Type != "cancel" {
		t.Fatalf("messages=%+v", r.m)
	}
}

func TestMoveDTUsesRealFrameIntervalAndBoundsLongGap(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(16 * time.Second)
	frame(g, 0, 1, 420, 400)
	syncFrame(g)
	c.Advance(1 * time.Millisecond)
	frame(g, 0, 1, 440, 400)
	syncFrame(g)
	moves := make([]Message, 0, 2)
	for _, m := range r.m {
		if m.Type == "move" {
			moves = append(moves, m)
		}
	}
	if len(moves) != 2 {
		t.Fatalf("moves=%+v, want both post-hold moves preserved", r.m)
	}
	if math.Abs(moves[0].DX-20*g.scale) > 0.01 {
		t.Fatalf("first post-hold move=%+v, want raw 20px increment without catch-up", moves[0])
	}
	if math.Abs(moves[0].DT-0.25) > 1e-9 || math.Abs(moves[1].DT-0.004) > 1e-9 {
		t.Fatalf("unexpected post-hold frame intervals=%+v, want 0.25s then 0.004s", moves)
	}

	g, r, c = newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(247 * time.Millisecond)
	frame(g, 0, 1, 420, 400)
	syncFrame(g)
	for _, m := range r.m {
		if m.Type == "move" {
			if math.Abs(m.DT-0.247) > 1e-9 {
				t.Fatalf("stationary gap DT=%v in %+v, want 0.247s", m.DT, r.m)
			}
			return
		}
	}
	t.Fatalf("messages=%+v, want a move after stationary gap", r.m)
}

func TestOneFingerSlotSwitchAfterTwoFingerDoesNotJump(t *testing.T) {
	g, r, c := newTestEngine()
	// Finger 0 moves fast (>800 px/s, >35px), so finger 1 landing rejects rebase.
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 450, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 450, 400)
	frame(g, 1, 2, 700, 400)
	syncFrame(g)
	// Finger 0 lifts while stationary Finger 1 remains; must NOT jump toward slot 1.
	r.m = nil
	c.Advance(20 * time.Millisecond)
	lift(g, 0)
	c.Advance(20 * time.Millisecond)
	frame(g, 1, 2, 700, 400)
	syncFrame(g)
	for _, m := range r.m {
		if m.Type == "move" && (math.Abs(m.DX) > 5 || math.Abs(m.DY) > 5) {
			t.Fatalf("slot switch emitted spurious cursor jump: %+v", r.m)
		}
	}
}

func TestSingleFrameScrollStartUsesRealFrameDurationForVelocity(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 400, 420)
	frame(g, 1, 2, 500, 420)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	lift(g, 0)
	lift(g, 1)
	for _, m := range r.m {
		if m.Type == "scrollEnd" {
			// 20px / 0.020s = 1000 px/s * (1.15 * 0.65) = 747.5 (NOT ~3737.5 from 4ms clamp!).
			if math.Abs(m.VY) > 1200 {
				t.Fatalf("artificial scrollEnd momentum spike: %+v", m)
			}
			return
		}
	}
	t.Fatalf("expected scrollEnd, got %+v", r.m)
}

func TestCommittedMoveRebaseAllowsScrollWithoutSurpriseRightClick(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 1, 415, 400)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 1, 425, 400) // moved=25px (<35px), speed ~416 px/s (<800), entered move
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 1, 2, 560, 410) // 2nd finger lands at 80ms <= 120ms -> rebase
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	lift(g, 0)
	lift(g, 1)
	for _, m := range r.m {
		if m.Type == "click" && m.Button == "right" {
			t.Fatalf("committed 25px move should not emit surprise right-click on lift: %+v", r.m)
		}
	}
}

func TestMTProtocolBOmittedRawXDoesNotTeleportToTop(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetRotation(90)

	// Touch 1 in slot 0 at RawX=650, RawY=500, then lift.
	frame(g, 0, 1, 650, 500)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	r.m = nil

	// Touch 2 in slot 0 at the SAME RawX=650: Linux MT Protocol B omits ABS_MT_POSITION_X
	// and only sends TRACKING_ID + ABS_MT_POSITION_Y.
	c.Advance(150 * time.Millisecond)
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_SLOT, Value: 0})
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_TRACKING_ID, Value: 2})
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_POSITION_Y, Value: 505})
	syncFrame(g)

	// Next frame: RawX changes slightly to 654 -> oriented ddy must be ~-4, NEVER -650!
	c.Advance(40 * time.Millisecond)
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_POSITION_X, Value: 654})
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_POSITION_Y, Value: 530})
	syncFrame(g)
	lift(g, 0)

	for _, m := range r.m {
		if m.Type == "move" && (m.DY < -100 || m.DY > 100) {
			t.Fatalf("cursor teleported vertically due to omitted MT-B RawX: %+v", r.m)
		}
	}
}

func TestSingleFrameSpikeGuardBoundary(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetRotation(0)

	// Legitimate fast flick (340px <= 350px) must pass through.
	frame(g, 0, 1, 200, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 540, 400)
	syncFrame(g)
	if len(r.m) != 0 {
		t.Fatalf("expected 340px flick to remain buffered, got %+v", r.m)
	}
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "move" {
		t.Fatalf("expected 340px flick to replay on lift, got %+v", r.m)
	}

	// Corrupt single-frame teleport (360px > 350px) must be ignored.
	r.m = nil
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 900, 400)
	syncFrame(g)
	if len(r.m) != 0 {
		t.Fatalf("expected 360px single-frame teleport to be suppressed, got %+v", r.m)
	}
}
