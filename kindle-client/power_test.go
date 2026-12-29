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
	if err := os.MkdirAll(filepath.Join(root, "class/net/usb0"), 0o755); err != nil {
		t.Fatal(err)
	}
	for path, value := range map[string]string{
		filepath.Join(battery, "capacity"):              "72\n",
		filepath.Join(battery, "status"):                "Charging\n",
		filepath.Join(charger, "online"):                "1\n",
		filepath.Join(root, "class/net/usb0/carrier"):   "1\n",
		filepath.Join(root, "class/net/usb0/operstate"): "up\n",
	} {
		if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := NewSysfsPowerReader(root).Read()
	if !got.Known || got.Capacity != 72 || !got.Charging || !got.ExternalPower || !got.USBKnown || !got.USBOnline {
		t.Fatalf("unexpected battery info: %+v", got)
	}
	missing := NewSysfsPowerReader(filepath.Join(t.TempDir(), "missing")).Read()
	if missing.Known || missing.Capacity != -1 {
		t.Fatalf("missing sysfs should be unknown: %+v", missing)
	}
}

func TestSysfsPowerReaderFullChargeAndUSBStates(t *testing.T) {
	makeSnapshot := func(t *testing.T, status, chargerOnline, chargerStatus, carrier, operstate string, withUSB bool) BatteryInfo {
		t.Helper()
		root := t.TempDir()
		battery := filepath.Join(root, "class/power_supply/max77796-battery")
		charger := filepath.Join(root, "class/power_supply/max77796-charger")
		if err := os.MkdirAll(battery, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(charger, 0o755); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{
			filepath.Join(battery, "capacity"): "104\n",
			filepath.Join(battery, "status"):   status + "\n",
			filepath.Join(charger, "online"):   chargerOnline + "\n",
			filepath.Join(charger, "status"):   chargerStatus + "\n",
		}
		if withUSB {
			net := filepath.Join(root, "class/net/usb0")
			if err := os.MkdirAll(net, 0o755); err != nil {
				t.Fatal(err)
			}
			files[filepath.Join(net, "operstate")] = operstate + "\n"
			if carrier != "" {
				files[filepath.Join(net, "carrier")] = carrier + "\n"
			}
		}
		for path, value := range files {
			if err := os.WriteFile(path, []byte(value), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return NewSysfsPowerReader(root).Read()
	}
	full := makeSnapshot(t, "Full", "0", "Full", "1", "up", true)
	if full.Capacity != 100 || full.Charging || !full.ExternalPower || !full.USBKnown || !full.USBOnline {
		t.Fatalf("full USB snapshot: %+v", full)
	}
	for _, name := range []string{"carrier offline", "operstate down"} {
		var got BatteryInfo
		if name == "carrier offline" {
			got = makeSnapshot(t, "Full", "0", "Full", "0", "up", true)
		} else {
			got = makeSnapshot(t, "Full", "0", "Full", "", "down", true)
		}
		if !got.USBKnown || got.USBOnline {
			t.Fatalf("%s: %+v", name, got)
		}
	}
	wall := makeSnapshot(t, "Charging", "1", "", "", "", false)
	if !wall.Known || !wall.ExternalPower || !wall.Charging || !wall.USBKnown || wall.USBOnline {
		t.Fatalf("wall charger snapshot: %+v", wall)
	}
	missing := NewSysfsPowerReader(filepath.Join(t.TempDir(), "missing")).Read()
	if missing.Known || missing.USBKnown || missing.Capacity != -1 {
		t.Fatalf("non-Kindle snapshot: %+v", missing)
	}

	// Partial battery (status missing) resets Capacity to -1; non-ENOENT carrier error stays USBKnown=false.
	errRoot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(errRoot, "class/power_supply/max77796-battery"), 0o755)
	_ = os.WriteFile(filepath.Join(errRoot, "class/power_supply/max77796-battery/capacity"), []byte("80\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(errRoot, "class/net/usb0/carrier"), 0o755) // directory causes EISDIR read error
	_ = os.WriteFile(filepath.Join(errRoot, "class/net/usb0/operstate"), []byte("up\n"), 0o644)
	partial := NewSysfsPowerReader(errRoot).Read()
	if partial.Known || partial.Capacity != -1 || partial.USBKnown {
		t.Fatalf("partial/transient error snapshot: %+v", partial)
	}
}

func TestPowerPolicyExternalPowerAtFullAndOverWiFi(t *testing.T) {
	now := time.Unix(1000, 0)
	full := BatteryInfo{Known: true, Capacity: 100, ExternalPower: true}
	p := &PowerPolicy{}
	if got := p.Evaluate(now, full, true, "USB", now, time.Time{}); got != PowerActive {
		t.Fatalf("full external power on USB=%v", got)
	}
	if got := p.Evaluate(now.Add(2*time.Minute), full, true, "WIFI", now, time.Time{}); got != PowerActive {
		t.Fatalf("full external power over Wi-Fi=%v", got)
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
	emergency.ExternalPower = true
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
