package main

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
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
	mode         LightMode
	statePath    string
	hadSaved     bool
	savedAuto    string
	savedLevel   string
	applyEnabled bool
	standbyOff   bool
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
	}
}

func (f *FrontlightController) Mode() LightMode {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mode
}

func (f *FrontlightController) Start() {
	f.mu.Lock()
	if f.applyEnabled {
		if out, err := exec.Command("lipc-get-prop", "com.lab126.powerd", "flAuto").Output(); err == nil {
			f.savedAuto = strings.TrimSpace(string(out))
			f.hadSaved = true
		}
		if out, err := exec.Command("lipc-get-prop", "com.lab126.powerd", "flIntensity").Output(); err == nil {
			f.savedLevel = strings.TrimSpace(string(out))
		}
	}
	mode := f.mode
	f.mu.Unlock()
	f.apply(mode)
}

func (f *FrontlightController) Cycle() LightMode {
	f.mu.Lock()
	f.mode = f.mode.Next()
	f.standbyOff = false
	mode := f.mode
	statePath := f.statePath
	f.mu.Unlock()
	if statePath != "" {
		_ = os.WriteFile(statePath, []byte(string(mode)+"\n"), 0o600)
	}
	f.apply(mode)
	return mode
}

func (f *FrontlightController) Restore() {
	f.mu.Lock()
	apply := f.applyEnabled && f.hadSaved
	savedAuto := f.savedAuto
	savedLevel := f.savedLevel
	f.mu.Unlock()
	if !apply {
		return
	}
	if savedAuto != "" {
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flAuto", savedAuto).Run()
	}
	if savedAuto == "0" && savedLevel != "" {
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flIntensity", savedLevel).Run()
	}
}

func (f *FrontlightController) SetStandbyOff(off bool) {
	f.mu.Lock()
	if f.standbyOff == off {
		f.mu.Unlock()
		return
	}
	f.standbyOff = off
	mode := f.mode
	f.mu.Unlock()
	if off {
		if !f.applyEnabled {
			return
		}
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flAuto", "0").Run()
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flIntensity", "0").Run()
		return
	}
	f.apply(mode)
}

func (f *FrontlightController) apply(mode LightMode) {
	f.mu.Lock()
	off := f.standbyOff
	applyEnabled := f.applyEnabled
	f.mu.Unlock()
	if !applyEnabled || off {
		return
	}
	switch mode {
	case LightOff:
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flAuto", "0").Run()
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flIntensity", "0").Run()
	case LightLow:
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flAuto", "0").Run()
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flIntensity", strconv.Itoa(5)).Run()
	case LightMid:
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flAuto", "0").Run()
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flIntensity", strconv.Itoa(12)).Run()
	case LightAuto:
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "flAuto", "1").Run()
	}
}
