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
	found := false
	for _, m := range r.m {
		if m.Type == "gesture" && m.Name == "spaceRight" {
			found = true
		}
	}
	if !found {
		t.Fatalf("swipe=%+v", r.m)
	}
}
