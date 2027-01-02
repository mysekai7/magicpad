package main

import (
	"math"
	"testing"
	"time"
)

func newStatsEngine() (*GestureEngine, *recorder, *fakeClock, *StatsTracker) {
	g, r, c := newTestEngine()
	stats := NewStatsTracker(nil)
	g.SetStatsTracker(stats)
	return g, r, c, stats
}

func messageCount(messages []Message, typ string) int {
	count := 0
	for _, message := range messages {
		if message.Type == typ {
			count++
		}
	}
	return count
}

func TestColdStaggeredTwoFingerLandingDropsPendingMoveAndScrolls(t *testing.T) {
	g, r, c, stats := newStatsEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 420, 400)
	syncFrame(g)
	if messageCount(r.m, "move") != 0 {
		t.Fatalf("staggered move escaped before second finger: %+v", r.m)
	}
	c.Advance(10 * time.Millisecond)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	if got := stats.diagnostics["pre2f_drop"]; got != 1 {
		t.Fatalf("pre2f_drop=%d, want 1", got)
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 440, 420)
	frame(g, 1, 2, 520, 420)
	syncFrame(g)
	if g.mode != "scroll" || messageCount(r.m, "scrollStart") != 1 {
		t.Fatalf("gesture did not enter scroll: mode=%q messages=%+v", g.mode, r.m)
	}
}

func TestPostScrollBrushDropsPendingMoveWithoutClick(t *testing.T) {
	g, r, c, stats := newStatsEngine()
	frame(g, 0, 1, 400, 500)
	frame(g, 1, 2, 500, 500)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 1, 400, 450)
	frame(g, 1, 2, 500, 450)
	syncFrame(g)
	lift(g, 0)
	lift(g, 1)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 3, 400, 450)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 3, 420, 450)
	syncFrame(g)
	lift(g, 0)
	if messageCount(r.m, "move") != 0 || messageCount(r.m, "click") != 0 {
		t.Fatalf("post-scroll brush emitted cursor output: %+v", r.m)
	}
	if got := stats.diagnostics["pre2f_drop"]; got != 1 {
		t.Fatalf("pre2f_drop=%d, want 1", got)
	}
}

func TestColdShortFlickReplaysBufferedMoveWithOriginalDT(t *testing.T) {
	g, r, c, _ := newStatsEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 420, 400)
	syncFrame(g)
	if messageCount(r.m, "move") != 0 {
		t.Fatalf("move emitted before cold gate expired: %+v", r.m)
	}
	c.Advance(5 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "move" || math.Abs(r.m[0].DT-0.02) > 1e-9 {
		t.Fatalf("replayed move=%+v, want original dt", r.m)
	}
}

func TestScrollRejoinDropsTransitionFrameAndResetsVelocityBaseline(t *testing.T) {
	g, r, c, stats := newStatsEngine()
	frame(g, 0, 1, 300, 500)
	frame(g, 1, 2, 500, 500)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 1, 300, 450)
	frame(g, 1, 2, 500, 450)
	syncFrame(g)
	if g.mode != "scroll" {
		t.Fatalf("expected scroll mode, got %q", g.mode)
	}
	before := messageCount(r.m, "scrollMove")
	lift(g, 0)
	c.Advance(10 * time.Millisecond)
	frame(g, 0, 3, 300, 450)
	frame(g, 1, 2, 500, 450)
	syncFrame(g)
	if messageCount(r.m, "scrollMove") != before {
		t.Fatalf("rejoin emitted a jump frame: %+v", r.m)
	}
	if got := stats.diagnostics["scroll_rejoin"]; got != 1 {
		t.Fatalf("scroll_rejoin=%d, want 1", got)
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 3, 300, 430)
	frame(g, 1, 2, 500, 430)
	syncFrame(g)
	if messageCount(r.m, "scrollMove") != before+1 {
		t.Fatalf("post-rejoin scroll frame missing: %+v", r.m)
	}
}

func TestTwoFingerSpikeDropsAndLateMoveRebaseCounts(t *testing.T) {
	g, r, c, stats := newStatsEngine()
	frame(g, 0, 1, 300, 500)
	frame(g, 1, 2, 500, 500)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 1, 300, 450)
	frame(g, 1, 2, 500, 450)
	syncFrame(g)
	before := messageCount(r.m, "scrollMove")
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 300, 900)
	frame(g, 1, 2, 500, 900)
	syncFrame(g)
	if messageCount(r.m, "scrollMove") != before || stats.diagnostics["spike_drop"] == 0 {
		t.Fatalf("spike was not dropped: messages=%+v stats=%v", r.m, stats.diagnostics)
	}

	g.Reset()
	r.m = nil
	c.Advance(time.Second)
	frame(g, 0, 3, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 3, 440, 400)
	syncFrame(g)
	c.Advance(200 * time.Millisecond)
	frame(g, 1, 4, 500, 400)
	syncFrame(g)
	if stats.diagnostics["rclick_rebase"] == 0 {
		t.Fatalf("late move to two-finger rebase was not counted: %+v", stats.diagnostics)
	}
}

func TestClockRollbackDoesNotEnablePostScrollGate(t *testing.T) {
	g, r, c, stats := newStatsEngine()
	frame(g, 0, 1, 400, 500)
	frame(g, 1, 2, 500, 500)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 1, 400, 450)
	frame(g, 1, 2, 500, 450)
	syncFrame(g)
	lift(g, 0)
	lift(g, 1)
	r.m = nil
	// Simulate wall-clock rollback before next stroke.
	c.t = c.t.Add(-500 * time.Millisecond)
	frame(g, 0, 3, 400, 450)
	syncFrame(g)
	if g.postScrollPending {
		t.Fatalf("wall-clock rollback should not activate postScrollPending")
	}
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 3, 420, 450)
	syncFrame(g)
	c.Advance(5 * time.Millisecond)
	lift(g, 0)
	if messageCount(r.m, "move") != 1 || stats.diagnostics["pre2f_drop"] != 0 {
		t.Fatalf("rolled-back cold flick should replay move without pre2f_drop: msgs=%+v stats=%+v", r.m, stats.diagnostics)
	}
}

func TestDoubleTapDragConfigStillGuardsOrdinaryStaggeredTwoFingerLanding(t *testing.T) {
	g, r, c, stats := newStatsEngine()
	g.SetDragLock(false)
	g.SetDoubleTapDrag(true)
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 420, 400)
	syncFrame(g)
	if messageCount(r.m, "move") != 0 {
		t.Fatalf("doubleTapDrag config disabled ordinary pending-move gate: %+v", r.m)
	}
	c.Advance(10 * time.Millisecond)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	if stats.diagnostics["pre2f_drop"] != 1 {
		t.Fatalf("expected pre2f_drop=1 with doubleTapDrag enabled, got %d", stats.diagnostics["pre2f_drop"])
	}
}
