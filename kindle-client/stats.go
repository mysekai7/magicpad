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

	frames            uint64
	firstFrame        time.Time
	lastFrame         time.Time
	totalFrameDT      time.Duration
	maxFrameDT        time.Duration
	activeIntervals   uint64
	events            map[string]uint64
	diagnostics       map[string]uint64
	eventRecords      uint64
	lastFlushedFrames uint64
	lastFlushedEvents uint64
	taps              uint64
	tapDuration       time.Duration
	maxTap            time.Duration
	tapTravel         float64
	maxTravel         float64
}

func NewStatsTracker(w io.Writer) *StatsTracker {
	if w == nil {
		w = os.Stderr
	}
	return &StatsTracker{w: w, events: make(map[string]uint64), diagnostics: make(map[string]uint64)}
}

func (s *StatsTracker) RecordFrame(now time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.firstFrame.IsZero() {
		s.firstFrame = now
	}
	if !s.lastFrame.IsZero() {
		dt := now.Sub(s.lastFrame)
		if dt > 0 && dt <= 250*time.Millisecond {
			s.totalFrameDT += dt
			s.activeIntervals++
			if dt > s.maxFrameDT {
				s.maxFrameDT = dt
			}
		}
	}
	s.lastFrame = now
	s.frames++
}

func (s *StatsTracker) RecordStrokeEnd() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.lastFrame = time.Time{}
	s.mu.Unlock()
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
	s.eventRecords++
	s.mu.Unlock()
}

func (s *StatsTracker) RecordCounter(name string) {
	if s == nil || name == "" {
		return
	}
	s.mu.Lock()
	s.diagnostics[name]++
	s.eventRecords++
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
	s.eventRecords++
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
	s.RecordUntappedLiftFor(0)
}

func (s *StatsTracker) RecordUntappedLiftFor(fingers int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.events["untapped_lifts"]++
	switch fingers {
	case 1:
		s.diagnostics["untap_1f"]++
	case 2:
		s.diagnostics["untap_2f"]++
	case 3:
		s.diagnostics["untap_3f"]++
	}
	s.eventRecords++
	s.mu.Unlock()
}

func (s *StatsTracker) RecordShortcut() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.events["shortcut"]++
	s.eventRecords++
	s.mu.Unlock()
}

func (s *StatsTracker) summaryLocked() string {
	avgDT := 0.0
	if s.activeIntervals > 0 {
		avgDT = float64(s.totalFrameDT.Microseconds()) / 1000 / float64(s.activeIntervals)
	}
	hz := 0.0
	if avgDT > 0 {
		hz = 1000 / avgDT
	}
	avgTap := 0.0
	avgTravel := 0.0
	if s.taps > 0 {
		avgTap = float64(s.tapDuration.Microseconds()) / 1000 / float64(s.taps)
		avgTravel = s.tapTravel / float64(s.taps)
	}
	count := func(name string) uint64 { return s.events[name] }
	diag := func(name string) uint64 { return s.diagnostics[name] }
	return fmt.Sprintf("frames=%d hz=%.1f dt_avg_ms=%.1f dt_max_ms=%.1f events=move:%d,click_l:%d,click_r:%d,click_m:%d,scroll:%d,pinch:%d,swipe:%d,drag:%d,shortcut:%d untapped=%d taps=%d tap_avg_ms=%.1f tap_max_ms=%.1f travel_avg_px=%.1f travel_max_px=%.1f diag=spike_drop:%d,syn_drop:%d,shield_break:%d,drag_lock:%d,drag_lock_to:%d,rclick_rebase:%d,pre2f_drop:%d,scroll_rejoin:%d,hold_select:%d,untap_1f:%d,untap_2f:%d,untap_3f:%d", s.frames, hz, avgDT, float64(s.maxFrameDT.Microseconds())/1000, count("move"), count("click_left"), count("click_right"), count("click_middle"), count("scroll"), count("pinch"), count("swipe"), count("phys_drag"), count("shortcut"), count("untapped_lifts"), s.taps, avgTap, float64(s.maxTap.Microseconds())/1000, avgTravel, s.maxTravel, diag("spike_drop"), diag("syn_drop"), diag("tap_shield_break"), diag("drag_lock"), diag("drag_lock_timeout"), diag("rclick_rebase"), diag("pre2f_drop"), diag("scroll_rejoin"), diag("hold_select"), diag("untap_1f"), diag("untap_2f"), diag("untap_3f"))
}

func (s *StatsTracker) Summary() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.summaryLocked()
}

func (s *StatsTracker) SummaryIfChanged() (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frames == s.lastFlushedFrames && s.eventRecords == s.lastFlushedEvents {
		return "", false
	}
	s.lastFlushedFrames = s.frames
	s.lastFlushedEvents = s.eventRecords
	return s.summaryLocked(), true
}

func (s *StatsTracker) PrintSummary() {
	if s == nil || s.w == nil {
		return
	}
	fmt.Fprintln(s.w, s.Summary())
}
