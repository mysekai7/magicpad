package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LightMode string

const (
	LightOff  LightMode = "off"
	LightLow  LightMode = "low"
	LightMid  LightMode = "mid"
	LightAuto LightMode = "auto"
)

var lightOrder = []LightMode{LightOff, LightLow, LightMid, LightAuto}

func ParseLightMode(s string) LightMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "off", "0":
		return LightOff
	case "low":
		return LightLow
	case "mid", "medium":
		return LightMid
	case "auto":
		return LightAuto
	default:
		return LightLow
	}
}

func (m LightMode) Next() LightMode {
	for i, mode := range lightOrder {
		if mode == m {
			return lightOrder[(i+1)%len(lightOrder)]
		}
	}
	return LightOff
}

func (m LightMode) Label() string {
	switch m {
	case LightOff:
		return "LIGHT:OFF"
	case LightLow:
		return "LIGHT:LOW"
	case LightMid:
		return "LIGHT:MID"
	case LightAuto:
		return "LIGHT:AUTO"
	default:
		return "LIGHT:LOW"
	}
}

type FrontlightController struct {
	mu           sync.Mutex
	hwMu         sync.Mutex
	mode         LightMode
	statePath    string
	hadSaved     bool
	savedAuto    string
	savedLevel   string
	applyEnabled bool
	standbyOff   bool
	pulseAllowed bool
	restored     bool
	pulseGen     uint64
	pulseCancel  chan struct{}
	pulseDone    chan struct{}
	runner       func(name string, args ...string) ([]byte, error)
	pulseStep    time.Duration
}

func NewFrontlightController(initial LightMode, statePath string, applyEnabled bool) *FrontlightController {
	mode := initial
	if statePath != "" {
		if b, err := os.ReadFile(statePath); err == nil {
			raw := strings.TrimSpace(string(b))
			if raw != "" {
				mode = ParseLightMode(raw)
			}
		}
	}
	return &FrontlightController{
		mode:         mode,
		statePath:    statePath,
		applyEnabled: applyEnabled,
		pulseAllowed: true,
		runner:       func(name string, args ...string) ([]byte, error) { return exec.Command(name, args...).Output() },
		pulseStep:    220 * time.Millisecond,
	}
}

func (f *FrontlightController) Mode() LightMode {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mode
}

func (f *FrontlightController) cancelPulseLocked() chan struct{} {
	f.pulseGen++
	if f.pulseCancel != nil {
		close(f.pulseCancel)
		f.pulseCancel = nil
	}
	done := f.pulseDone
	f.pulseDone = nil
	return done
}

func (f *FrontlightController) waitPulse(done chan struct{}) {
	if done != nil {
		<-done
	}
}

func (f *FrontlightController) run(name string, args ...string) ([]byte, error) {
	if f.runner == nil {
		return nil, nil
	}
	return f.runner(name, args...)
}

func (f *FrontlightController) Start() {
	f.mu.Lock()
	done := f.cancelPulseLocked()
	apply := f.applyEnabled && !f.restored
	f.mu.Unlock()
	f.waitPulse(done)
	if !apply {
		return
	}
	f.hwMu.Lock()
	if out, err := f.run("lipc-get-prop", "com.lab126.powerd", "flAuto"); err == nil {
		f.mu.Lock()
		f.savedAuto = strings.TrimSpace(string(out))
		f.hadSaved = true
		f.mu.Unlock()
	}
	if out, err := f.run("lipc-get-prop", "com.lab126.powerd", "flIntensity"); err == nil {
		f.mu.Lock()
		f.savedLevel = strings.TrimSpace(string(out))
		f.mu.Unlock()
	}
	f.applyCurrentHardwareLocked()
	f.hwMu.Unlock()
}

func (f *FrontlightController) Cycle() LightMode {
	f.mu.Lock()
	f.mode = f.mode.Next()
	f.standbyOff = false
	f.pulseAllowed = true
	mode := f.mode
	statePath := f.statePath
	done := f.cancelPulseLocked()
	f.mu.Unlock()
	f.waitPulse(done)
	if statePath != "" {
		_ = os.WriteFile(statePath, []byte(string(mode)+"\n"), 0o600)
	}
	f.hwMu.Lock()
	f.applyCurrentHardwareLocked()
	f.hwMu.Unlock()
	return mode
}

func (f *FrontlightController) Restore() {
	f.mu.Lock()
	f.restored = true
	done := f.cancelPulseLocked()
	apply := f.applyEnabled && f.hadSaved
	savedAuto, savedLevel := f.savedAuto, f.savedLevel
	f.mu.Unlock()
	f.waitPulse(done)
	if !apply {
		return
	}
	f.hwMu.Lock()
	if savedAuto != "" {
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flAuto", savedAuto)
	}
	if savedAuto == "0" && savedLevel != "" {
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flIntensity", savedLevel)
	}
	f.hwMu.Unlock()
}

func (f *FrontlightController) SetStandbyOff(off bool) {
	f.SetPowerPolicy(off, !off)
}

func (f *FrontlightController) SetPowerPolicy(standbyOff bool, allowPulse bool) {
	f.mu.Lock()
	changed := f.standbyOff != standbyOff || f.pulseAllowed != allowPulse
	f.standbyOff = standbyOff
	f.pulseAllowed = allowPulse
	done := f.cancelPulseLocked()
	f.mu.Unlock()
	if !changed && done == nil {
		return
	}
	f.waitPulse(done)
	f.hwMu.Lock()
	f.applyCurrentHardwareLocked()
	f.hwMu.Unlock()
}

// applyCurrentHardwareLocked reads the latest desired state under f.mu while
// holding f.hwMu (lock order: hwMu -> mu) so concurrent transitions never write
// an obsolete snapshot to hardware.
func (f *FrontlightController) applyCurrentHardwareLocked() {
	f.mu.Lock()
	apply := f.applyEnabled && !f.restored
	mode, standbyOff := f.mode, f.standbyOff
	f.mu.Unlock()
	if !apply {
		return
	}
	f.applyHardware(mode, standbyOff)
}

func (f *FrontlightController) applyHardware(mode LightMode, standbyOff bool) {
	if standbyOff {
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flAuto", "0")
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flIntensity", "0")
		return
	}
	switch mode {
	case LightOff:
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flAuto", "0")
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flIntensity", "0")
	case LightLow:
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flAuto", "0")
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flIntensity", "5")
	case LightMid:
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flAuto", "0")
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flIntensity", "12")
	case LightAuto:
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flAuto", "1")
	}
}

// apply is retained for package callers that used the pre-alert controller.
func (f *FrontlightController) apply(mode LightMode) {
	f.mu.Lock()
	f.mode = mode
	done := f.cancelPulseLocked()
	f.mu.Unlock()
	f.waitPulse(done)
	f.hwMu.Lock()
	f.applyCurrentHardwareLocked()
	f.hwMu.Unlock()
}

func (f *FrontlightController) PulseAlert(kind AlertPulseKind) bool {
	if kind == AlertPulseNone {
		return false
	}
	f.mu.Lock()
	if !f.applyEnabled || f.restored || !f.pulseAllowed {
		f.mu.Unlock()
		return false
	}
	oldDone := f.cancelPulseLocked()
	f.pulseGen++
	gen := f.pulseGen
	cancel := make(chan struct{})
	done := make(chan struct{})
	f.pulseCancel, f.pulseDone = cancel, done
	step := f.pulseStep
	if step <= 0 {
		step = time.Millisecond
	}
	f.mu.Unlock()
	go f.runPulse(kind, gen, cancel, done, oldDone, step)
	return true
}

func (f *FrontlightController) pulseValid(gen uint64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pulseGen == gen && !f.restored && f.applyEnabled && f.pulseAllowed
}

func (f *FrontlightController) runPulse(kind AlertPulseKind, gen uint64, cancel <-chan struct{}, done chan struct{}, oldDone chan struct{}, step time.Duration) {
	defer func() {
		f.mu.Lock()
		if f.pulseGen == gen {
			f.pulseCancel = nil
			f.pulseDone = nil
		}
		f.mu.Unlock()
		close(done)
	}()
	if oldDone != nil {
		<-oldDone
	}
	if !f.pulseValid(gen) {
		return
	}
	first, second := 0, 0
	f.hwMu.Lock()
	if !f.pulseValid(gen) {
		f.hwMu.Unlock()
		return
	}
	f.mu.Lock()
	mode, standbyOff := f.mode, f.standbyOff
	f.mu.Unlock()
	switch {
	case standbyOff || mode == LightOff:
		first, second = 12, 0
	case mode == LightLow:
		first, second = 16, 2
	case mode == LightMid:
		first, second = 22, 4
	case mode == LightAuto:
		cur := 10
		if out, err := f.run("lipc-get-prop", "com.lab126.powerd", "flIntensity"); err == nil {
			if n, e := strconv.Atoi(strings.TrimSpace(string(out))); e == nil && n >= 0 && n <= 24 {
				cur = n
			}
		}
		if cur >= 18 {
			// Already near max brightness: dip immediately so the first pulse is visible.
			first, second = 2, cur
		} else {
			first, second = frontlightMinInt(24, cur+10), maxInt(0, cur-6)
		}
	}
	_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flAuto", "0")
	_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flIntensity", strconv.Itoa(first))
	f.hwMu.Unlock()

	count := 2
	if kind == AlertPulseFail {
		count = 3
	}
	for i := 0; i < count; i++ {
		if !waitPulseStep(cancel, step) || !f.pulseValid(gen) {
			return
		}
		f.hwMu.Lock()
		if !f.pulseValid(gen) {
			f.hwMu.Unlock()
			return
		}
		_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flIntensity", strconv.Itoa(second))
		f.hwMu.Unlock()
		if !waitPulseStep(cancel, step) || !f.pulseValid(gen) {
			return
		}
		if i+1 < count {
			f.hwMu.Lock()
			if f.pulseValid(gen) {
				_, _ = f.run("lipc-set-prop", "com.lab126.powerd", "flIntensity", strconv.Itoa(first))
			}
			f.hwMu.Unlock()
		}
	}
	f.hwMu.Lock()
	if f.pulseValid(gen) {
		f.applyCurrentHardwareLocked()
	}
	f.hwMu.Unlock()
}

func waitPulseStep(cancel <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-cancel:
		return false
	}
}

func frontlightMinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
