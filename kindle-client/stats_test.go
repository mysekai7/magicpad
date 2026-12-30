package main

import (
	"strings"
	"testing"
	"time"
)

func TestStatsTrackerSummaryIsAggregateOnly(t *testing.T) {
	var b strings.Builder
	s := NewStatsTracker(&b)
	t0 := time.Unix(0, 0)
	s.RecordFrame(t0)
	s.RecordFrame(t0.Add(10 * time.Millisecond))
	s.RecordEvent(Message{Type: "click", Button: "left"})
	s.RecordEvent(Message{Type: "move"})
	s.RecordTap(20*time.Millisecond, 4)
	s.RecordShortcut()
	s.RecordUntappedLiftFor(1)
	s.RecordUntappedLiftFor(2)
	s.RecordUntappedLiftFor(3)
	s.PrintSummary()
	out := b.String()
	if strings.Contains(out, "\n\n") || strings.Count(out, "\n") != 1 {
		t.Fatalf("summary is not a single line: %q", out)
	}
	for _, want := range []string{"click_l:1", "move:1", "shortcut:1", "untapped=3", "untap_1f:1", "untap_2f:1", "untap_3f:1", "tap_avg_ms", "diag=spike_drop:0"} {
		if !strings.Contains(out, want) {
			t.Fatalf("summary=%q missing %q", out, want)
		}
	}
	for _, pii := range []string{"400", "secret", "MAGICPAD"} {
		if strings.Contains(out, pii) {
			t.Fatalf("summary contains PII-like text %q: %q", pii, out)
		}
	}
}

func TestStatsTrackerIgnoresIdleGapsAndFlushesOnlyChanges(t *testing.T) {
	s := NewStatsTracker(nil)
	t0 := time.Unix(0, 0)
	s.RecordFrame(t0)
	s.RecordFrame(t0.Add(20 * time.Millisecond))
	s.RecordFrame(t0.Add(1 * time.Second))
	s.RecordFrame(t0.Add(1030 * time.Millisecond))

	first, changed := s.SummaryIfChanged()
	if !changed {
		t.Fatal("initial recorded frames must flush")
	}
	for _, want := range []string{"frames=4", "hz=40.0", "dt_avg_ms=25.0", "dt_max_ms=30.0"} {
		if !strings.Contains(first, want) {
			t.Fatalf("summary=%q missing %q", first, want)
		}
	}
	if second, changed := s.SummaryIfChanged(); changed || second != "" {
		t.Fatalf("idle flush=%q changed=%v, want empty unchanged flush", second, changed)
	}
	s.RecordCounter("syn_drop")
	third, changed := s.SummaryIfChanged()
	if !changed || !strings.Contains(third, "syn_drop:1") {
		t.Fatalf("counter flush=%q changed=%v", third, changed)
	}
}

func TestStatsTrackerStrokeBoundaryExcludesInterStrokeGap(t *testing.T) {
	s := NewStatsTracker(nil)
	t0 := time.Unix(0, 0)
	s.RecordFrame(t0)
	s.RecordFrame(t0.Add(20 * time.Millisecond))
	s.RecordFrame(t0.Add(50 * time.Millisecond))
	s.RecordStrokeEnd()
	s.RecordFrame(t0.Add(250 * time.Millisecond))
	s.RecordFrame(t0.Add(270 * time.Millisecond))

	summary := s.Summary()
	for _, want := range []string{"frames=5", "hz=42.9", "dt_avg_ms=23.3", "dt_max_ms=30.0"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary=%q missing %q", summary, want)
		}
	}
}
