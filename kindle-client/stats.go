package main

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// StatsTracker stores aggregate gesture timing and event counts only. It never
// records text, coordinates, or individual touch identifiers.
type StatsTracker struct {
	mu sync.Mutex
	w  io.Writer

	frames       uint64
	firstFrame   time.Time
	lastFrame    time.Time
	totalFrameDT time.Duration
	maxFrameDT   time.Duration
	events       map[string]uint64
	taps         uint64
	tapDuration  time.Duration
	maxTap       time.Duration
	tapTravel    float64
	maxTravel    float64
}

func NewStatsTracker(w io.Writer) *StatsTracker {
	if w == nil {
		w = os.Stderr
	}
	return &StatsTracker{w: w, events: make(map[string]uint64)}
}

func (s *StatsTracker) RecordFrame(now time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.firstFrame.IsZero() {
		s.firstFrame = now
	} else {
		dt := now.Sub(s.lastFrame)
		if dt < 0 {
			dt = 0
		}
		s.totalFrameDT += dt
		if dt > s.maxFrameDT {
			s.maxFrameDT = dt
		}
	}
	s.lastFrame = now
	s.frames++
}

func (s *StatsTracker) RecordEvent(m Message) {
	if s == nil {
		return
	}
	name := ""
	switch m.Type {
	case "move":
		name = "move"
	case "click":
		name = "click_" + m.Button
	case "scrollStart", "scrollMove", "scrollEnd":
		name = "scroll"
	case "pinch":
		name = "pinch"
	case "gesture":
		name = "swipe"
	case "dragStart", "dragMove", "dragEnd":
		name = "phys_drag"
	}
	if name == "" {
		return
	}
	s.mu.Lock()
	s.events[name]++
	s.mu.Unlock()
}

func (s *StatsTracker) RecordTap(duration time.Duration, travel float64) {
	if s == nil {
		return
	}
	if duration < 0 {
		duration = 0
	}
	if travel < 0 {
		travel = 0
	}
	s.mu.Lock()
	s.taps++
	s.tapDuration += duration
	if duration > s.maxTap {
		s.maxTap = duration
	}
	s.tapTravel += travel
	if travel > s.maxTravel {
		s.maxTravel = travel
	}
	s.mu.Unlock()
}

func (s *StatsTracker) RecordUntappedLift() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.events["untapped_lifts"]++
	s.mu.Unlock()
}

func (s *StatsTracker) RecordShortcut() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.events["shortcut"]++
	s.mu.Unlock()
}

func (s *StatsTracker) Summary() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	avgDT := 0.0
	if s.frames > 1 {
		avgDT = float64(s.totalFrameDT.Microseconds()) / 1000 / float64(s.frames-1)
	}
	hz := 0.0
	if s.frames > 1 && s.lastFrame.After(s.firstFrame) {
		hz = float64(s.frames-1) / s.lastFrame.Sub(s.firstFrame).Seconds()
	}
	avgTap := 0.0
	avgTravel := 0.0
	if s.taps > 0 {
		avgTap = float64(s.tapDuration.Microseconds()) / 1000 / float64(s.taps)
		avgTravel = s.tapTravel / float64(s.taps)
	}
	count := func(name string) uint64 { return s.events[name] }
	return fmt.Sprintf("frames=%d hz=%.1f dt_avg_ms=%.2f dt_max_ms=%.2f events=move:%d click_left:%d click_right:%d click_middle:%d scroll:%d pinch:%d swipe:%d phys_drag:%d shortcut:%d untapped_lifts:%d\ntaps=%d tap_avg_ms=%.2f tap_max_ms=%.2f travel_avg_px=%.2f travel_max_px=%.2f", s.frames, hz, avgDT, float64(s.maxFrameDT.Microseconds())/1000, count("move"), count("click_left"), count("click_right"), count("click_middle"), count("scroll"), count("pinch"), count("swipe"), count("phys_drag"), count("shortcut"), count("untapped_lifts"), s.taps, avgTap, float64(s.maxTap.Microseconds())/1000, avgTravel, s.maxTravel)
}

func (s *StatsTracker) PrintSummary() {
	if s == nil || s.w == nil {
		return
	}
	fmt.Fprintln(s.w, s.Summary())
}
