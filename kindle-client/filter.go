package main

import (
	"math"
	"time"
)

const (
	minCutoff = 1.5
	beta      = 0.020
	dCutoff   = 1.0
)

// OneEuroFilter smooths a position while preserving responsive motion. The
// filtered position is the state, so each update returns only its incremental
// change and cannot accumulate integration drift.
type OneEuroFilter struct {
	seeded     bool
	last       time.Time
	prevRawX   float64
	prevRawY   float64
	filteredX  float64
	filteredY  float64
	filteredDX float64
	filteredDY float64
}

func (f *OneEuroFilter) Reset() {
	*f = OneEuroFilter{}
}

func (f *OneEuroFilter) Seed(x, y float64, t time.Time) (float64, float64) {
	f.seeded = true
	f.last = t
	f.prevRawX = x
	f.prevRawY = y
	f.filteredX = x
	f.filteredY = y
	f.filteredDX = 0
	f.filteredDY = 0
	return 0, 0
}

func oneEuroAlpha(dt, cutoff float64) float64 {
	tau := 1 / (2 * math.Pi * cutoff)
	return 1 / (1 + tau/dt)
}

func (f *OneEuroFilter) Update(x, y float64, t time.Time) (float64, float64) {
	if !f.seeded {
		return f.Seed(x, y, t)
	}
	dt := t.Sub(f.last).Seconds()
	if dt <= 0 || dt > 0.080 {
		return f.Seed(x, y, t)
	}

	rawDX := (x - f.prevRawX) / dt
	rawDY := (y - f.prevRawY) / dt
	dAlpha := oneEuroAlpha(dt, dCutoff)
	f.filteredDX += dAlpha * (rawDX - f.filteredDX)
	f.filteredDY += dAlpha * (rawDY - f.filteredDY)
	cutoff := minCutoff + beta*math.Hypot(f.filteredDX, f.filteredDY)
	alpha := oneEuroAlpha(dt, cutoff)
	previousX, previousY := f.filteredX, f.filteredY
	f.filteredX += alpha * (x - f.filteredX)
	f.filteredY += alpha * (y - f.filteredY)
	f.prevRawX = x
	f.prevRawY = y
	f.last = t
	return f.filteredX - previousX, f.filteredY - previousY
}
