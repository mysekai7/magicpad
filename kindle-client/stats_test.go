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
	s.RecordUntappedLift()
	s.PrintSummary()
	out := b.String()
	for _, want := range []string{"click_left:1", "move:1", "shortcut:1", "untapped_lifts:1", "tap_avg_ms"} {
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
