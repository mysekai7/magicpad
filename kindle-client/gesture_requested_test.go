package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func TestMicroMoveBreaksGraceWithOnlyCurrentRawDelta(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(5 * time.Millisecond)
	frame(g, 0, 1, 418, 400)
	syncFrame(g)
	if len(r.m) != 0 {
		t.Fatalf("messages=%+v, want the first move buffered", r.m)
	}
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "move" || r.m[0].DX != 18*g.scale {
		t.Fatalf("messages=%+v, want only the current raw increment on lift", r.m)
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

	// 17.1px leftward fingertip roll during a 100ms tap (e.g. closing browser tabs):
	// MUST NOT move the cursor before clicking!
	r.m = nil
	c.Advance(300 * time.Millisecond)
	frame(g, 0, 2, 400, 400)
	syncFrame(g)
	c.Advance(100 * time.Millisecond)
	frame(g, 0, 2, 383, 400)
	syncFrame(g)
	c.Advance(1 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "left" {
		t.Fatalf("17.1px slow rolled tap must click with ZERO cursor drift, got: %+v", r.m)
	}
}

func TestSlowMicroAimingMovesAfterTapShield(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 1, 404, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 1, 408, 400)
	syncFrame(g)
	c.Advance(70 * time.Millisecond)
	frame(g, 0, 1, 412, 400)
	syncFrame(g)
	lift(g, 0)
	if len(r.m) == 0 || r.m[len(r.m)-1].Type != "move" || r.m[len(r.m)-1].DX <= 0 {
		t.Fatalf("expected a precision micro-move after 160ms without click, got: %+v", r.m)
	}
}

func TestTwoFingerScrollPreservesTiltedAndCurvedDeltas(t *testing.T) {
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

func TestCleanTapTimeouts(t *testing.T) {
	tests := []struct {
		name       string
		fingers    int
		elapsed    time.Duration
		wantButton string
	}{
		{name: "one finger within relaxed timeout", fingers: 1, elapsed: 310 * time.Millisecond, wantButton: "left"},
		{name: "one finger past relaxed timeout", fingers: 1, elapsed: 341 * time.Millisecond},
		{name: "two fingers within relaxed timeout", fingers: 2, elapsed: 290 * time.Millisecond, wantButton: "right"},
		{name: "two fingers past relaxed timeout", fingers: 2, elapsed: 321 * time.Millisecond},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g, r, c := newTestEngine()
			for slot := 0; slot < tt.fingers; slot++ {
				frame(g, slot, slot+1, 400+slot*100, 400)
			}
			syncFrame(g)
			c.Advance(tt.elapsed)
			for slot := 0; slot < tt.fingers; slot++ {
				lift(g, slot)
			}
			if tt.wantButton == "" {
				if len(r.m) != 0 {
					t.Fatalf("messages=%+v, want no click", r.m)
				}
				return
			}
			if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != tt.wantButton {
				t.Fatalf("messages=%+v, want %s click", r.m, tt.wantButton)
			}
		})
	}
}

func TestGestureEngineResetsStatsStrokeOnLiftAndSynDropped(t *testing.T) {
	g, _, c := newTestEngine()
	stats := NewStatsTracker(nil)
	g.SetStatsTracker(stats)

	// Stroke 1: two frames 20ms apart, then lift.
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 402, 400)
	syncFrame(g)
	lift(g, 0)

	// 200ms inter-stroke pause (<250ms cap) must NOT count as frame jitter.
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 2, 410, 400)
	syncFrame(g)
	c.Advance(25 * time.Millisecond)
	frame(g, 0, 2, 412, 400)
	syncFrame(g)

	// SYN_DROPPED followed by 200ms gap must also reset lastFrame.
	g.ProcessEvent(InputEvent{Type: EV_SYN, Code: SYN_DROPPED})
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 3, 420, 400)
	syncFrame(g)
	c.Advance(15 * time.Millisecond)
	frame(g, 0, 3, 422, 400)
	syncFrame(g)
	lift(g, 0)

	summary := stats.Summary()
	if !strings.Contains(summary, "dt_max_ms=25.0") {
		t.Fatalf("expected dt_max_ms=25.0 excluding 200ms inter-stroke/SYN_DROPPED gaps, got: %s", summary)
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

func TestFastSwipeBreaksShieldWithOnlyIncrementalRawDelta(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(20 * time.Millisecond)
	frame(g, 0, 1, 412, 400)
	syncFrame(g)
	if len(r.m) != 0 {
		t.Fatalf("messages=%+v, want one buffered raw incremental move", r.m)
	}
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "move" || r.m[0].DX != 12*g.scale || math.Abs(r.m[0].DT-0.02) > 1e-9 {
		t.Fatalf("messages=%+v, want one raw incremental move with the real 20ms frame interval on lift", r.m)
	}
}

func TestShieldBreakAt100msUsesPreviousFrameInterval(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(84 * time.Millisecond)
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(16 * time.Millisecond)
	frame(g, 0, 1, 412, 400)
	syncFrame(g)
	if len(r.m) != 1 || r.m[0].Type != "move" {
		t.Fatalf("messages=%+v, want one move at shield break", r.m)
	}
	if r.m[0].DX != 12*g.scale || math.Abs(r.m[0].DT-0.016) > 1e-9 {
		t.Fatalf("move=%+v, want raw 12px delta and 16ms frame interval", r.m[0])
	}
}

func TestTwoFingerScrollPreservesSmallTilts(t *testing.T) {
	for _, tilt := range []float64{5, 10, 15} {
		t.Run(fmt.Sprintf("%.0f_degrees", tilt), func(t *testing.T) {
			g, r, c := newTestEngine()
			frame(g, 0, 1, 400, 400)
			frame(g, 1, 2, 500, 400)
			syncFrame(g)
			x, y := 400.0, 400.0
			for i := 0; i < 25; i++ {
				c.Advance(20 * time.Millisecond)
				y += 20
				x += 20 * math.Tan(tilt*math.Pi/180)
				frame(g, 0, 1, int(math.Round(x)), int(math.Round(y)))
				frame(g, 1, 2, int(math.Round(x+100)), int(math.Round(y)))
				syncFrame(g)
				if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX == 0 || got.DY == 0 {
					t.Fatalf("tilt %.0f° emitted incomplete scroll at frame %d: %+v", tilt, i, got)
				}
			}
		})
	}
}

func TestTwoFingerScrollPreservesBothAxesAfterTurnReports(t *testing.T) {
	t.Run("vertical", func(t *testing.T) {
		g, r, c := newTestEngine()
		frame(g, 0, 1, 400, 400)
		frame(g, 1, 2, 500, 400)
		syncFrame(g)
		c.Advance(20 * time.Millisecond)
		frame(g, 0, 1, 402, 420)
		frame(g, 1, 2, 502, 420)
		syncFrame(g)
		for i := 0; i < 2; i++ {
			c.Advance(20 * time.Millisecond)
			frame(g, 0, 1, 422+20*i, 420)
			frame(g, 1, 2, 522+20*i, 420)
			syncFrame(g)
			if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX <= 0 || got.DY != 0 {
				t.Fatalf("vertical curve scroll=%+v, want full 2D delta", got)
			}
		}
	})

	t.Run("horizontal", func(t *testing.T) {
		g, r, c := newTestEngine()
		frame(g, 0, 1, 400, 400)
		frame(g, 1, 2, 500, 400)
		syncFrame(g)
		c.Advance(20 * time.Millisecond)
		frame(g, 0, 1, 420, 402)
		frame(g, 1, 2, 520, 402)
		syncFrame(g)
		for i := 0; i < 2; i++ {
			c.Advance(20 * time.Millisecond)
			frame(g, 0, 1, 420, 422+20*i)
			frame(g, 1, 2, 520, 422+20*i)
			syncFrame(g)
			if got := r.m[len(r.m)-1]; got.Type != "scrollMove" || got.DX != 0 || got.DY <= 0 {
				t.Fatalf("horizontal curve scroll=%+v, want full 2D delta", got)
			}
		}
	})
}

func TestStaggeredSecondFingerRebasesOnlySlowShortMove(t *testing.T) {
	t.Run("slow short move rebases", func(t *testing.T) {
		g, r, c := newTestEngine()
		frame(g, 0, 1, 400, 400)
		syncFrame(g)
		c.Advance(60 * time.Millisecond)
		frame(g, 0, 1, 412, 400)
		syncFrame(g)
		c.Advance(10 * time.Millisecond)
		frame(g, 1, 2, 500, 400)
		syncFrame(g)
		if len(r.m) != 0 || g.startCount != 2 || g.mode != "" {
			t.Fatalf("messages=%+v startCount=%d mode=%q, want clean rebase", r.m, g.startCount, g.mode)
		}
	})

	t.Run("late second finger rebases fast move into scroll", func(t *testing.T) {
		g, r, c := newTestEngine()
		frame(g, 0, 1, 400, 400)
		syncFrame(g)
		c.Advance(50 * time.Millisecond)
		frame(g, 0, 1, 440, 400)
		syncFrame(g)
		c.Advance(10 * time.Millisecond)
		frame(g, 1, 2, 500, 400)
		syncFrame(g)
		if g.mode != "" || len(r.m) == 0 || r.m[0].Type != "move" {
			t.Fatalf("messages=%+v mode=%q, want move followed by a clean rebase", r.m, g.mode)
		}
		c.Advance(20 * time.Millisecond)
		frame(g, 0, 1, 460, 400)
		frame(g, 1, 2, 520, 400)
		syncFrame(g)
		seenScroll := false
		for _, m := range r.m {
			if m.Type == "scrollMove" {
				seenScroll = true
			}
			if m.Type == "click" && m.Button == "right" {
				t.Fatalf("messages=%+v, late two-finger landing emitted a spurious right-click", r.m)
			}
		}
		if !seenScroll {
			t.Fatalf("messages=%+v, want immediate two-finger scrolling after late landing", r.m)
		}
		lift(g, 0)
		lift(g, 1)
		for _, m := range r.m {
			if m.Type == "click" && m.Button == "right" {
				t.Fatalf("messages=%+v, late two-finger lift emitted a spurious right-click", r.m)
			}
		}
	})
}
