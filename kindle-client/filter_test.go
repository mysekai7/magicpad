package main

import (
	"math"
	"testing"
	"time"
)

func TestOneEuroFilterSmoothsNearRest(t *testing.T) {
	var f OneEuroFilter
	t0 := time.Unix(0, 0)
	f.Seed(100, 100, t0)
	dx, dy := f.Update(101, 100, t0.Add(16*time.Millisecond))
	if dx <= 0 || dx >= 1 || dy != 0 {
		t.Fatalf("near-rest update=(%v,%v), want a positive smoothed x delta below raw", dx, dy)
	}
}

func TestOneEuroFilterRespondsToHighSpeedMotion(t *testing.T) {
	var f OneEuroFilter
	t0 := time.Unix(0, 0)
	f.Seed(0, 0, t0)
	dx, _ := f.Update(100, 0, t0.Add(16*time.Millisecond))
	if dx <= 1 {
		t.Fatalf("high-speed delta=%v, want responsive movement", dx)
	}
}

func TestOneEuroFilterReseedsAfterStationaryPauseWithoutCatchUp(t *testing.T) {
	var f OneEuroFilter
	t0 := time.Unix(0, 0)
	f.Seed(0, 0, t0)
	f.Update(10, 0, t0.Add(16*time.Millisecond))
	dx, dy := f.Update(100, 20, t0.Add(120*time.Millisecond))
	if dx != 0 || dy != 0 {
		t.Fatalf("paused update=(%v,%v), want zero catch-up delta", dx, dy)
	}
	dx, dy = f.Update(101, 21, t0.Add(136*time.Millisecond))
	if dx == 0 && dy == 0 {
		t.Fatal("post-reseed movement must remain observable")
	}
}

func TestOneEuroFilterIncrementalDeltasHaveNoDrift(t *testing.T) {
	var f OneEuroFilter
	t0 := time.Unix(0, 0)
	f.Seed(0, 0, t0)
	var sumX, sumY float64
	for i := 1; i <= 20; i++ {
		dx, dy := f.Update(float64(i*3), float64(i*2), t0.Add(time.Duration(i)*16*time.Millisecond))
		sumX += dx
		sumY += dy
	}
	if math.Abs(sumX-f.filteredX) > 1e-9 || math.Abs(sumY-f.filteredY) > 1e-9 {
		t.Fatalf("summed delta=(%v,%v), filtered position=(%v,%v)", sumX, sumY, f.filteredX, f.filteredY)
	}
}
