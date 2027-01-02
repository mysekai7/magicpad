package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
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

func TestFrontlightPulseWaveformsAndCancellation(t *testing.T) {
	type call struct {
		name string
		args []string
	}
	var callsMu sync.Mutex
	var calls []call
	runner := func(name string, args ...string) ([]byte, error) {
		callsMu.Lock()
		calls = append(calls, call{name: name, args: append([]string(nil), args...)})
		callsMu.Unlock()
		if name == "lipc-get-prop" && args[len(args)-1] == "flIntensity" {
			return []byte("12\n"), nil
		}
		return nil, nil
	}
	fl := NewFrontlightController(LightMid, "", true)
	fl.runner = runner
	fl.pulseStep = time.Millisecond
	fl.Start()
	callsMu.Lock()
	calls = nil
	callsMu.Unlock()
	if !fl.PulseAlert(AlertPulseWait) {
		t.Fatal("wait pulse was rejected")
	}
	fl.mu.Lock()
	done := fl.pulseDone
	fl.mu.Unlock()
	<-done
	callsMu.Lock()
	seen22, seen4, restored12 := false, false, false
	for _, c := range calls {
		if c.name == "lipc-set-prop" && len(c.args) == 3 && c.args[1] == "flIntensity" {
			switch c.args[2] {
			case "22":
				seen22 = true
			case "4":
				seen4 = true
			case "12":
				restored12 = true
			}
		}
	}
	callsMu.Unlock()
	if !seen22 || !seen4 || !restored12 {
		t.Fatalf("mid waveform missing peak/trough/restore: %+v", calls)
	}

	fl.pulseStep = 50 * time.Millisecond
	if !fl.PulseAlert(AlertPulseFail) {
		t.Fatal("fail pulse was rejected")
	}
	time.Sleep(5 * time.Millisecond)
	fl.Cycle()
	if fl.pulseCancel != nil {
		t.Fatal("cycle left pulse active")
	}

	fl.SetPowerPolicy(true, false)
	if fl.PulseAlert(AlertPulseWait) {
		t.Fatal("pulse allowed while power policy blocks it")
	}
	fl.Restore()
}

func TestFrontlightPulseModesAndAutoFallback(t *testing.T) {
	runAndCollect := func(mode LightMode, standbyOff bool, autoIntensity string, autoErr error, kind AlertPulseKind) (intensities []string, autoCalls []string) {
		var mu sync.Mutex
		fl := NewFrontlightController(mode, "", true)
		fl.pulseStep = time.Millisecond
		fl.runner = func(name string, args ...string) ([]byte, error) {
			if name == "lipc-get-prop" && len(args) == 2 && args[1] == "flIntensity" {
				if autoErr != nil {
					return nil, autoErr
				}
				return []byte(autoIntensity), nil
			}
			if name == "lipc-set-prop" && len(args) == 3 {
				mu.Lock()
				if args[1] == "flIntensity" {
					intensities = append(intensities, args[2])
				} else if args[1] == "flAuto" {
					autoCalls = append(autoCalls, args[2])
				}
				mu.Unlock()
			}
			return nil, nil
		}
		if standbyOff {
			fl.SetPowerPolicy(true, true)
			mu.Lock()
			intensities, autoCalls = nil, nil
			mu.Unlock()
		}
		if !fl.PulseAlert(kind) {
			t.Fatalf("mode=%s standby=%v pulse rejected", mode, standbyOff)
		}
		fl.mu.Lock()
		done := fl.pulseDone
		fl.mu.Unlock()
		<-done
		return intensities, autoCalls
	}

	// Wireless-idle standbyOff pulses 12/0 twice and restores 0.
	ints, _ := runAndCollect(LightMid, true, "", nil, AlertPulseWait)
	if len(ints) != 5 || ints[0] != "12" || ints[1] != "0" || ints[2] != "12" || ints[3] != "0" || ints[4] != "0" {
		t.Fatalf("wireless idle wait intensities=%v", ints)
	}

	// FAIL emits 3 pulses (first, second, first, second, first, second, restore).
	ints, _ = runAndCollect(LightLow, false, "", nil, AlertPulseFail)
	if len(ints) != 7 || ints[0] != "16" || ints[1] != "2" || ints[6] != "5" {
		t.Fatalf("low fail intensities=%v", ints)
	}

	// LightAuto at high brightness (>=18) dips immediately to 2, then restores flAuto=1.
	ints, autos := runAndCollect(LightAuto, false, "20\n", nil, AlertPulseWait)
	if len(ints) != 4 || ints[0] != "2" || ints[1] != "20" || ints[2] != "2" || ints[3] != "20" {
		t.Fatalf("auto high intensities=%v", ints)
	}
	if len(autos) < 2 || autos[0] != "0" || autos[len(autos)-1] != "1" {
		t.Fatalf("auto high flAuto=%v", autos)
	}

	// LightAuto read failure falls back to cur=10 -> peak=20, trough=4, restores flAuto=1.
	ints, autos = runAndCollect(LightAuto, false, "", os.ErrNotExist, AlertPulseWait)
	if len(ints) != 4 || ints[0] != "20" || ints[1] != "4" {
		t.Fatalf("auto fallback intensities=%v", ints)
	}
	if len(autos) < 2 || autos[len(autos)-1] != "1" {
		t.Fatalf("auto fallback flAuto=%v", autos)
	}
}

func TestFrontlightConcurrentCycleAndStandbyConvergesToFinalState(t *testing.T) {
	var mu sync.Mutex
	lastAuto, lastIntensity := "", ""
	cycleEnteredWrite := make(chan struct{})
	releaseCycleWrite := make(chan struct{})
	once := sync.Once{}

	fl := NewFrontlightController(LightLow, "", true)
	fl.runner = func(name string, args ...string) ([]byte, error) {
		if name == "lipc-set-prop" && len(args) == 3 {
			once.Do(func() {
				close(cycleEnteredWrite)
				<-releaseCycleWrite
			})
			mu.Lock()
			if args[1] == "flAuto" {
				lastAuto = args[2]
			} else if args[1] == "flIntensity" {
				lastIntensity = args[2]
			}
			mu.Unlock()
		}
		return nil, nil
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		fl.Cycle()
	}()
	<-cycleEnteredWrite

	// While Cycle holds hwMu, standby takes effect in state and waits for hwMu.
	wg.Add(1)
	go func() {
		defer wg.Done()
		fl.SetPowerPolicy(true, false)
	}()
	// Wait briefly until standbyOff is recorded in state, then release Cycle.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		fl.mu.Lock()
		off := fl.standbyOff
		fl.mu.Unlock()
		if off {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(releaseCycleWrite)
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if lastAuto != "0" || lastIntensity != "0" {
		t.Fatalf("hardware did not converge to standby off: flAuto=%q flIntensity=%q", lastAuto, lastIntensity)
	}
}
