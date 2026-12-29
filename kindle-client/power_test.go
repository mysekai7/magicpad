package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSysfsPowerReader(t *testing.T) {
	root := t.TempDir()
	battery := filepath.Join(root, "class/power_supply/max77796-battery")
	charger := filepath.Join(root, "class/power_supply/max77796-charger")
	if err := os.MkdirAll(battery, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(charger, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, value := range map[string]string{
		filepath.Join(battery, "capacity"): "72\n",
		filepath.Join(battery, "status"):   "Charging\n",
		filepath.Join(charger, "online"):   "1\n",
	} {
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := NewSysfsPowerReader(root).Read()
	if !got.Known || got.Capacity != 72 || !got.Charging || !got.USBOnline {
		t.Fatalf("unexpected battery info: %+v", got)
	}
	missing := NewSysfsPowerReader(filepath.Join(t.TempDir(), "missing")).Read()
	if missing.Known || missing.Capacity != -1 {
		t.Fatalf("missing sysfs should be unknown: %+v", missing)
	}
}

func TestPowerPolicyStatesAndHysteresis(t *testing.T) {
	now := time.Unix(1000, 0)
	bat := BatteryInfo{Known: true, Capacity: 50}
	p := &PowerPolicy{}
	if got := p.Evaluate(now, bat, true, "USB", now, time.Time{}); got != PowerActive {
		t.Fatalf("active=%v", got)
	}
	if got := p.Evaluate(now.Add(60*time.Second), bat, true, "WIFI", now, time.Time{}); got != PowerWirelessIdle {
		t.Fatalf("idle=%v", got)
	}
	if got := p.Evaluate(now.Add(59*time.Second), bat, false, "", now, now); got != PowerActive {
		t.Fatalf("disconnected before timeout=%v", got)
	}
	if got := p.Evaluate(now.Add(60*time.Second), bat, false, "", now, now); got != PowerDisconnectedStandby {
		t.Fatalf("standby=%v", got)
	}
	if got := p.Evaluate(now.Add(61*time.Second), bat, true, "USB", now, time.Time{}); got != PowerActive {
		t.Fatalf("standby wake=%v", got)
	}

	low := BatteryInfo{Known: true, Capacity: 15}
	if got := p.Evaluate(now, low, true, "WIFI", now, time.Time{}); got != PowerActive {
		t.Fatalf("low battery with recent input=%v", got)
	}
	if got := p.Evaluate(now.Add(30*time.Second), low, true, "WIFI", now, time.Time{}); got != PowerLowBatterySleep {
		t.Fatalf("low sleep=%v", got)
	}
	low.Capacity = 18
	if got := p.Evaluate(now.Add(31*time.Second), low, true, "WIFI", now, time.Time{}); got != PowerLowBatterySleep {
		t.Fatalf("hysteresis at 18%%=%v", got)
	}
	low.Capacity = 21
	if got := p.Evaluate(now.Add(32*time.Second), low, true, "WIFI", now, time.Time{}); got != PowerActive {
		t.Fatalf("hysteresis wake=%v", got)
	}

	p = &PowerPolicy{}
	emergency := BatteryInfo{Known: true, Capacity: 8}
	if got := p.Evaluate(now, emergency, true, "WIFI", now, time.Time{}); got != PowerLowBatterySleep {
		t.Fatalf("emergency=%v", got)
	}
	emergency.USBOnline = true
	if got := p.Evaluate(now.Add(time.Second), emergency, true, "USB", now, time.Time{}); got != PowerActive {
		t.Fatalf("charger wake=%v", got)
	}

	// Transient unknown battery reads must fail closed while in low-battery sleep.
	p = &PowerPolicy{}
	if got := p.Evaluate(now, BatteryInfo{Known: true, Capacity: 8}, false, "", now, now); got != PowerLowBatterySleep {
		t.Fatalf("enter low sleep=%v", got)
	}
	if got := p.Evaluate(now.Add(5*time.Second), BatteryInfo{Known: false, Capacity: -1}, true, "USB", now.Add(5*time.Second), time.Time{}); got != PowerLowBatterySleep {
		t.Fatalf("unknown battery should stay in low-battery sleep, got=%v", got)
	}
}
