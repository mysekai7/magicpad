package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRenderUIImage(t *testing.T) {
	for _, rot := range []int{0, 90, 180, 270} {
		path := filepath.Join(t.TempDir(), "ui.png")
		if err := RenderUIImage(path, rot, true, "swipe"); err != nil {
			t.Fatalf("rotate=%d: %v", rot, err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != RawWidth || img.Bounds().Dy() != RawHeight {
			t.Fatalf("rotate=%d bounds=%v", rot, img.Bounds())
		}
	}
}

func TestRenderUIImageAtDrawsClockInCenter(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "c1.png")
	p2 := filepath.Join(dir, "c2.png")
	t1 := time.Date(2026, 12, 27, 20, 38, 0, 0, time.FixedZone("CST", 8*3600))
	t2 := time.Date(2026, 12, 27, 11, 11, 0, 0, time.FixedZone("CST", 8*3600))
	if err := RenderUIImageAt(p1, 90, true, "swipe", t1); err != nil {
		t.Fatal(err)
	}
	if err := RenderUIImageAt(p2, 90, true, "swipe", t2); err != nil {
		t.Fatal(err)
	}
	b1, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := os.ReadFile(p2)
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) == string(b2) {
		t.Fatalf("expected different PNG output for 20:38 vs 11:11")
	}
}
