package main

import (
	"strings"
	"testing"
	"time"
)

func TestDerivePetStatePriorityAndBoundaries(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	started := now.Add(-time.Minute)
	wait := "review pr"
	telemetry := &Telemetry{System: SystemMetrics{CPUPercent: 80}, T3: &T3Metrics{Available: true, RunningThreads: 2, WaitingThreads: 2, FailedThreads: 1, WaitingTitle: &wait}}
	state := DerivePetState(true, PowerActive, telemetry, BatteryInfo{Known: true, Capacity: 10}, now, started, time.Time{})
	if state.Mood != PetMoodAlertFail || state.Bubble != "! FAIL" || !state.Inverted {
		t.Fatalf("fail priority: %+v", state)
	}
	telemetry.T3.FailedThreads = 0
	state = DerivePetState(true, PowerActive, telemetry, BatteryInfo{}, now, started, time.Time{})
	if state.Mood != PetMoodAlertWait || state.Bubble != "! REVIEW PR" {
		t.Fatalf("wait priority: %+v", state)
	}
	telemetry.T3.WaitingThreads = 0
	state = DerivePetState(true, PowerActive, telemetry, BatteryInfo{Known: true, Capacity: 20}, now, started, time.Time{})
	if state.Mood != PetMoodLowBat {
		t.Fatalf("battery priority: %+v", state)
	}
	state = DerivePetState(true, PowerActive, &Telemetry{System: SystemMetrics{CPUPercent: 55}}, BatteryInfo{}, now, started, time.Time{})
	if state.Mood != PetMoodCoding || state.Bubble != "BUSY" {
		t.Fatalf("cpu busy: %+v", state)
	}
	last := now.Add(-90 * time.Second)
	state = DerivePetState(true, PowerActive, nil, BatteryInfo{}, now, started, last)
	if state.Mood != PetMoodIdle {
		t.Fatalf("happy boundary: %+v", state)
	}
	state = DerivePetState(true, PowerActive, nil, BatteryInfo{}, now, now.Add(-5*time.Minute), time.Time{})
	if state.Mood != PetMoodSleep {
		t.Fatalf("startup idle boundary: %+v", state)
	}
}

func TestSanitizePetTitle(t *testing.T) {
	got := sanitizePetTitle(" a\n\tß!  review@pr  ", 12)
	if got != "A ! REVIEWPR" {
		t.Fatalf("sanitized=%q", got)
	}
	if len([]rune(sanitizePetTitle(strings.Repeat("a", 30), 12))) != 12 {
		t.Fatal("title was not truncated")
	}
	if sanitizePetTitle("\x00\x01中文", 12) != "" {
		t.Fatal("unsupported characters were retained")
	}
}

func TestPetSpritesCompleteAndDistinct(t *testing.T) {
	moods := []PetMood{
		PetMoodIdle,
		PetMoodHappy,
		PetMoodCoding,
		PetMoodSleep,
		PetMoodLowBat,
		PetMoodAlertWait,
		PetMoodAlertFail,
	}
	seenFrame0 := make(map[string]PetMood)
	for _, mood := range moods {
		for frame := 0; frame < 2; frame++ {
			rows := petSprites[frame][mood]
			if len(rows) != petSpriteHeight {
				t.Fatalf("mood=%s frame=%d rows=%d want=%d", mood, frame, len(rows), petSpriteHeight)
			}
			for rIdx, row := range rows {
				if len(row) != petSpriteWidth {
					t.Fatalf("mood=%s frame=%d row=%d width=%d want=%d", mood, frame, rIdx, len(row), petSpriteWidth)
				}
			}
		}
		f0 := strings.Join(petSprites[0][mood], "\n")
		f1 := strings.Join(petSprites[1][mood], "\n")
		if f0 == f1 {
			t.Fatalf("mood=%s has identical frame 0 and frame 1", mood)
		}
		if prev, dup := seenFrame0[f0]; dup {
			t.Fatalf("mood=%s duplicates sprite of mood=%s", mood, prev)
		}
		seenFrame0[f0] = mood
	}
}

func TestEnqueueLinkEventNonBlockingCoalescing(t *testing.T) {
	ch := make(chan linkEvent, 2)
	enqueueLinkEvent(ch, linkEvent{connected: true, label: "USB"})
	enqueueLinkEvent(ch, linkEvent{connected: false, label: ""})
	// Channel is full; a third send must not block and must preserve the newest event.
	enqueueLinkEvent(ch, linkEvent{connected: true, label: "WIFI"})
	first := <-ch
	second := <-ch
	if first.connected || second.connected != true || second.label != "WIFI" {
		t.Fatalf("unexpected coalesced events: first=%+v second=%+v", first, second)
	}
}
