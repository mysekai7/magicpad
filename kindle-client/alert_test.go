package main

import (
	"testing"
	"time"
)

func TestT3AlertTrackerEscalationCooldownAndReset(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	tracker := NewT3AlertTracker()
	tracker.now = func() time.Time { return now }
	tracker.cooldown = 15 * time.Second
	title := "WAITING JOB"
	base := Telemetry{T3: &T3Metrics{Available: true, WaitingTitle: &title}}
	if got := tracker.Observe(base); got != AlertPulseNone {
		t.Fatalf("baseline=%v", got)
	}
	base.T3.WaitingThreads = 1
	if got := tracker.Observe(base); got != AlertPulseWait {
		t.Fatalf("wait=%v", got)
	}
	base.T3.WaitingThreads = 2
	if got := tracker.Observe(base); got != AlertPulseNone {
		t.Fatalf("cooldown=%v", got)
	}
	now = now.Add(15 * time.Second)
	base.T3.FailedThreads = 1
	if got := tracker.Observe(base); got != AlertPulseFail {
		t.Fatalf("fail preemption=%v", got)
	}
	base.T3.FailedThreads = 2
	if got := tracker.Observe(base); got != AlertPulseNone {
		t.Fatalf("fail cooldown=%v", got)
	}
	tracker.Reset()
	base.T3.FailedThreads = 0
	base.T3.WaitingThreads = 0
	if got := tracker.Observe(base); got != AlertPulseNone {
		t.Fatalf("reset baseline=%v", got)
	}
}

func TestT3AlertTrackerTitleChangeAndUnavailableRecovery(t *testing.T) {
	now := time.Now()
	tracker := NewT3AlertTracker()
	tracker.now = func() time.Time { return now }
	a, b := "FIRST", "SECOND"
	if tracker.Observe(Telemetry{T3: &T3Metrics{Available: true, WaitingThreads: 1, WaitingTitle: &a}}) != AlertPulseNone {
		t.Fatal("initial pulse")
	}
	if tracker.Observe(Telemetry{T3: &T3Metrics{Available: true, WaitingThreads: 1, WaitingTitle: &b}}) != AlertPulseWait {
		t.Fatal("title change did not pulse")
	}
	if tracker.Observe(Telemetry{T3: nil}) != AlertPulseNone {
		t.Fatal("nil T3 pulse")
	}
	if tracker.Observe(Telemetry{T3: &T3Metrics{Available: true, WaitingThreads: 1, WaitingTitle: &b}}) != AlertPulseNone {
		t.Fatal("recovery false pulse")
	}
}
