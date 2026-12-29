package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// BatteryInfo is the local Kindle power snapshot. Capacity is -1 when it could
// not be read (which is normal on non-Kindle development hosts).
type BatteryInfo struct {
	Capacity  int
	Charging  bool
	USBOnline bool
	Known     bool
}

type PowerReader interface {
	Read() BatteryInfo
}

type SysfsPowerReader struct {
	root string
}

func NewSysfsPowerReader(root string) SysfsPowerReader {
	return SysfsPowerReader{root: root}
}

func (r SysfsPowerReader) path(parts ...string) string {
	root := r.root
	if root == "" {
		root = "/sys"
	}
	p := root
	for _, part := range parts {
		p += "/" + part
	}
	return p
}

func (r SysfsPowerReader) read(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func (r SysfsPowerReader) Read() BatteryInfo {
	info := BatteryInfo{Capacity: -1}
	capacity, okCapacity := r.read(r.path("class", "power_supply", "max77796-battery", "capacity"))
	status, okStatus := r.read(r.path("class", "power_supply", "max77796-battery", "status"))
	online, okOnline := r.read(r.path("class", "power_supply", "max77796-charger", "online"))
	validCapacity := false
	if okCapacity {
		if value, err := strconv.Atoi(capacity); err == nil {
			info.Capacity = value
			validCapacity = value >= 0
		}
	}
	if okStatus {
		info.Charging = status == "Charging" || status == "Full"
	}
	if okOnline {
		info.USBOnline = online == "1"
	}
	info.Known = validCapacity && okStatus && okOnline
	if !info.Known {
		info.Capacity = -1
	}
	return info
}

type PowerState int

const (
	PowerActive PowerState = iota
	PowerWirelessIdle
	PowerDisconnectedStandby
	PowerLowBatterySleep
)

// PowerPolicy keeps only the state needed for low-battery hysteresis. All
// transition decisions remain deterministic and have no side effects.
type PowerPolicy struct {
	state          PowerState
	sleepEnteredAt time.Time
}

func (p *PowerPolicy) Evaluate(now time.Time, bat BatteryInfo, connected bool, linkLabel string, lastInputAt time.Time, disconnectedSince time.Time) PowerState {
	if !bat.Known && p.state == PowerLowBatterySleep {
		// Fail closed: transient sysfs read errors must not exit low-battery sleep.
		return p.state
	}
	if bat.Known {
		if p.state == PowerLowBatterySleep {
			if bat.USBOnline || bat.Charging || bat.Capacity > 20 {
				p.state = PowerActive
				return p.state
			}
			// A physical wake followed by input gives a non-emergency battery a
			// short grace period before the safety net is re-applied.
			if bat.Capacity > 8 && lastInputAt.After(p.sleepEnteredAt) && now.Sub(lastInputAt) < 60*time.Second {
				p.state = PowerActive
				return p.state
			}
			return p.state
		}
		if !bat.USBOnline && !bat.Charging && bat.Capacity >= 0 {
			if bat.Capacity <= 8 || (bat.Capacity <= 15 && (!connected || elapsedAtLeast(now, lastInputAt, 30*time.Second))) {
				p.state = PowerLowBatterySleep
				p.sleepEnteredAt = now
				return p.state
			}
		}
	}
	if !connected && !disconnectedSince.IsZero() && elapsedAtLeast(now, disconnectedSince, 60*time.Second) {
		p.state = PowerDisconnectedStandby
		return p.state
	}
	if connected && linkLabel != "USB" && !bat.USBOnline && !bat.Charging && elapsedAtLeast(now, lastInputAt, 60*time.Second) {
		p.state = PowerWirelessIdle
		return p.state
	}
	p.state = PowerActive
	return p.state
}

func elapsedAtLeast(now, then time.Time, duration time.Duration) bool {
	return !then.IsZero() && now.Sub(then) >= duration
}
