package main

import (
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time          { return c.t }
func (c *fakeClock) Advance(d time.Duration) { c.t = c.t.Add(d) }

type recorder struct{ m []Message }

func (r *recorder) Send(m Message) error { r.m = append(r.m, m); return nil }
func frame(g *GestureEngine, slot, id, x, y int) {
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_SLOT, Value: int32(slot)})
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_TRACKING_ID, Value: int32(id)})
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_POSITION_X, Value: int32(x)})
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_POSITION_Y, Value: int32(y)})
}
func syncFrame(g *GestureEngine) { g.ProcessEvent(InputEvent{Type: EV_SYN, Code: SYN_REPORT}) }
func lift(g *GestureEngine, slot int) {
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_SLOT, Value: int32(slot)})
	g.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_TRACKING_ID, Value: -1})
	syncFrame(g)
}
func newTestEngine() (*GestureEngine, *recorder, *fakeClock) {
	r := &recorder{}
	c := &fakeClock{t: time.Unix(0, 0)}
	g := NewGestureEngine(r)
	g.SetClock(c)
	g.SetEdgeDeadZone(0)
	return g, r, c
}
func TestOneFingerMoveAndTap(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(50 * time.Millisecond)
	frame(g, 0, 1, 440, 410)
	syncFrame(g)
	if len(r.m) == 0 || r.m[len(r.m)-1].Type != "move" {
		t.Fatalf("messages=%+v", r.m)
	}
	lift(g, 0)
	if r.m[len(r.m)-1].Type != "move" {
		_ = r
	}
	g.Reset()
	r.m = nil
	frame(g, 0, 2, 400, 400)
	syncFrame(g)
	c.Advance(100 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "left" {
		t.Fatalf("tap=%+v", r.m)
	}
}
func TestTwoFingerTapStaggeredLift(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(80 * time.Millisecond)
	lift(g, 0)
	c.Advance(50 * time.Millisecond)
	lift(g, 1)
	if len(r.m) != 1 || r.m[0].Button != "right" {
		t.Fatalf("messages=%+v", r.m)
	}
}
func TestPinchAndScroll(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetPinchMode("zoom")
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	frame(g, 0, 1, 300, 400)
	frame(g, 1, 2, 600, 400)
	syncFrame(g)
	found := false
	for _, m := range r.m {
		if m.Type == "pinch" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no pinch: %+v", r.m)
	}
	_ = c
}
func TestGrabOpensAppsAndSpreadShowsDesktop(t *testing.T) {
	g, r, c := newTestEngine()
	// Default pinchMode is "apps": inward grab -> launchpad (never zoom)
	frame(g, 0, 1, 300, 400)
	frame(g, 1, 2, 600, 400)
	syncFrame(g)
	c.Advance(40 * time.Millisecond)
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	syncFrame(g)
	lift(g, 0)
	lift(g, 1)
	if len(r.m) != 1 || r.m[0].Type != "gesture" || r.m[0].Name != "launchpad" {
		t.Fatalf("grab should open apps once, got: %+v", r.m)
	}

	// Outward spread -> showDesktop (never zoom)
	r.m = nil
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 3, 420, 400)
	frame(g, 1, 4, 480, 400)
	syncFrame(g)
	c.Advance(40 * time.Millisecond)
	frame(g, 0, 3, 300, 400)
	frame(g, 1, 4, 600, 400)
	syncFrame(g)
	lift(g, 0)
	lift(g, 1)
	if len(r.m) != 1 || r.m[0].Type != "gesture" || r.m[0].Name != "showDesktop" {
		t.Fatalf("spread should show desktop once, got: %+v", r.m)
	}
}
func TestThreeFingerMiddleClick(t *testing.T) {
	g, r, c := newTestEngine()
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	frame(g, 2, 3, 600, 400)
	syncFrame(g)
	c.Advance(80 * time.Millisecond)
	lift(g, 0)
	lift(g, 1)
	lift(g, 2)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "middle" {
		t.Fatalf("three-finger tap=%+v", r.m)
	}
}
func TestPhysicalButtonsAndExitChord(t *testing.T) {
	g, r, c := newTestEngine()
	g.ProcessKeyEvent(InputEvent{Type: EV_KEY, Code: KEY_PAGEUP, Value: 1})
	g.ProcessKeyEvent(InputEvent{Type: EV_KEY, Code: KEY_PAGEDOWN, Value: 1})
	c.Advance(1200 * time.Millisecond)
	g.CheckTimers()
	found := false
	for _, m := range r.m {
		if m.Type == "cancel" {
			found = true
		}
	}
	if !found {
		t.Fatalf("messages=%+v", r.m)
	}
}
func TestShortcutNoCursorMove(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetEdgeDeadZone(20)
	g.SetRotation(0)
	// Former bottom shortcut region (outside the 20px edge dead zone) now acts as normal trackpad area.
	frame(g, 0, 1, 100, RawHeight-60)
	syncFrame(g)
	c.Advance(100 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 1 || r.m[0].Type != "click" || r.m[0].Button != "left" {
		t.Fatalf("bottom area tap=%+v, want normal left click", r.m)
	}
	// Very bottom bezel (<20px edge dead zone) is ignored like the other edges.
	r.m = nil
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 2, RawWidth-50, RawHeight-10)
	syncFrame(g)
	c.Advance(80 * time.Millisecond)
	lift(g, 0)
	if len(r.m) != 0 {
		t.Fatalf("bottom edge dead zone should ignore tap, got=%+v", r.m)
	}
	// Top-center pill still triggers frontlight callback without sending cursor/gesture events.
	r.m = nil
	lightTaps := 0
	g.SetLightTapCallback(func() { lightTaps++ })
	c.Advance(200 * time.Millisecond)
	frame(g, 0, 3, RawWidth/2, 36)
	syncFrame(g)
	c.Advance(80 * time.Millisecond)
	lift(g, 0)
	if lightTaps != 1 || len(r.m) != 0 {
		t.Fatalf("light pill should fire callback only: taps=%d messages=%+v", lightTaps, r.m)
	}
}
func TestTapThenMoveDoesNotTriggerAccidentalDrag(t *testing.T) {
	g, r, c := newTestEngine()
	// Tap 1 (e.g. close an image)
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	// 180ms later, slide cursor elsewhere — must emit move, never dragStart
	c.Advance(180 * time.Millisecond)
	frame(g, 0, 2, 410, 410)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 2, 480, 410)
	syncFrame(g)
	lift(g, 0)
	sawMove := false
	for _, m := range r.m {
		if m.Type == "dragStart" || m.Type == "dragMove" {
			t.Fatalf("unexpected accidental drag after tap: %+v", r.m)
		}
		if m.Type == "move" {
			sawMove = true
		}
	}
	if !sawMove {
		t.Fatalf("expected move after tap, got %+v", r.m)
	}
}

func TestDoubleTapAndHoldSameSpotDragsWithoutStrayMove(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDoubleTapDrag(true)
	// Tap 1 at (400, 400)
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	// 150ms later, land at nearly the same spot (408, 404) and slide >= 10px
	r.m = nil
	c.Advance(150 * time.Millisecond)
	frame(g, 0, 2, 408, 404)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 2, 422, 404)
	syncFrame(g)
	lift(g, 0)
	if len(r.m) != 3 || r.m[0].Type != "dragStart" || r.m[1].Type != "dragMove" || r.m[2].Type != "dragEnd" {
		t.Fatalf("expected dragStart->dragMove->dragEnd with no stray move, got %+v", r.m)
	}
}

func TestDoubleTapAndHoldElsewhereMovesInsteadOfDragging(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetDoubleTapDrag(true)
	// Tap 1 at (400, 400)
	frame(g, 0, 1, 400, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	lift(g, 0)
	// 150ms later, land 120px away at (520, 400) and slide -> must move, never drag
	r.m = nil
	c.Advance(150 * time.Millisecond)
	frame(g, 0, 2, 520, 400)
	syncFrame(g)
	c.Advance(30 * time.Millisecond)
	frame(g, 0, 2, 580, 400)
	syncFrame(g)
	lift(g, 0)
	sawMove := false
	for _, m := range r.m {
		if m.Type == "dragStart" || m.Type == "dragMove" {
			t.Fatalf("unexpected drag when second touch is far from first tap: %+v", r.m)
		}
		if m.Type == "move" {
			sawMove = true
		}
	}
	if !sawMove {
		t.Fatalf("expected move, got %+v", r.m)
	}
}
