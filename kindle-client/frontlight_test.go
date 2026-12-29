package main

import (
	"path/filepath"
	"testing"
)

func TestFrontlightCycleAndPersistence(t *testing.T) {
	stateFile := filepath.Join(t.TempDir(), "light_mode")
	fl := NewFrontlightController(LightLow, stateFile, false)
	if fl.Mode() != LightLow {
		t.Fatalf("initial=%s, want low", fl.Mode())
	}
	if got := fl.Cycle(); got != LightMid {
		t.Fatalf("after 1 cycle=%s, want mid", got)
	}
	if got := fl.Cycle(); got != LightAuto {
		t.Fatalf("after 2 cycles=%s, want auto", got)
	}
	if got := fl.Cycle(); got != LightOff {
		t.Fatalf("after 3 cycles=%s, want off", got)
	}
	// Reloading from persisted stateFile should remember "off"
	fl2 := NewFrontlightController(LightLow, stateFile, false)
	if fl2.Mode() != LightOff {
		t.Fatalf("reloaded=%s, want off", fl2.Mode())
	}
	if fl2.Mode().Label() != "LIGHT:OFF" {
		t.Fatalf("label=%q", fl2.Mode().Label())
	}
}

func TestFrontlightStandbyOverridePreservesModeAndCycleClearsIt(t *testing.T) {
	fl := NewFrontlightController(LightAuto, "", false)
	fl.SetStandbyOff(true)
	if fl.Mode() != LightAuto || !fl.standbyOff {
		t.Fatalf("standby changed persisted mode: mode=%v off=%v", fl.Mode(), fl.standbyOff)
	}
	fl.SetStandbyOff(false)
	if fl.Mode() != LightAuto || fl.standbyOff {
		t.Fatalf("resume changed persisted mode: mode=%v off=%v", fl.Mode(), fl.standbyOff)
	}
	fl.SetStandbyOff(true)
	if got := fl.Cycle(); got != LightOff {
		t.Fatalf("cycle=%v, want off", got)
	}
	if fl.standbyOff {
		t.Fatal("Cycle did not clear standby override")
	}
}
