package main

import (
	"testing"
	"time"
)

func TestThreeFingerDrag(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetThreeMode("drag")
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	frame(g, 2, 3, 600, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	frame(g, 0, 1, 450, 400)
	frame(g, 1, 2, 550, 400)
	frame(g, 2, 3, 650, 400)
	syncFrame(g)
	foundStart, foundMove := false, false
	for _, m := range r.m {
		if m.Type == "dragStart" {
			foundStart = true
		}
		if m.Type == "dragMove" {
			foundMove = true
		}
	}
	if !foundStart || !foundMove {
		t.Fatalf("drag=%+v", r.m)
	}
}
func TestThreeFingerSwipe(t *testing.T) {
	g, r, c := newTestEngine()
	g.SetThreeMode("swipe")
	frame(g, 0, 1, 400, 400)
	frame(g, 1, 2, 500, 400)
	frame(g, 2, 3, 600, 400)
	syncFrame(g)
	c.Advance(60 * time.Millisecond)
	frame(g, 0, 1, 250, 400)
	frame(g, 1, 2, 350, 400)
	frame(g, 2, 3, 450, 400)
	syncFrame(g)
	if len(r.m) != 2 || r.m[0].Type != "threeStart" || r.m[1].Type != "threeMove" || r.m[1].DX >= 0 {
		t.Fatalf("smart swipe start/move=%+v", r.m)
	}
	lift(g, 0)
	lift(g, 1)
	lift(g, 2)
	if len(r.m) != 3 || r.m[2].Type != "threeEnd" {
		t.Fatalf("smart swipe end=%+v", r.m)
	}
	for _, m := range r.m {
		if m.Type == "move" || m.Type == "scrollMove" {
			t.Fatalf("stray cursor/scroll message=%+v", r.m)
		}
	}
}
