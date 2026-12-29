package main

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

// BatteryInfo is the local Kindle power snapshot. Capacity is -1 when it could
// not be read (which is normal on non-Kindle development hosts).
type BatteryInfo struct {
	Capacity      int
	Charging      bool
	ExternalPower bool
	USBOnline     bool
	USBKnown      bool
	Known         bool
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

func (r SysfsPowerReader) read(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func (r SysfsPowerReader) Read() BatteryInfo {
	info := BatteryInfo{Capacity: -1}
	capacity, capacityErr := r.read(r.path("class", "power_supply", "max77796-battery", "capacity"))
	status, statusErr := r.read(r.path("class", "power_supply", "max77796-battery", "status"))
	chargerOnline, chargerOnlineErr := r.read(r.path("class", "power_supply", "max77796-charger", "online"))
	chargerStatus, chargerStatusErr := r.read(r.path("class", "power_supply", "max77796-charger", "status"))
	operstate, operstateErr := r.read(r.path("class", "net", "usb0", "operstate"))
	carrier, carrierErr := r.read(r.path("class", "net", "usb0", "carrier"))

	okCapacity := capacityErr == nil
	okStatus := statusErr == nil
	validCapacity := false
	if okCapacity {
		if value, err := strconv.Atoi(capacity); err == nil && value >= 0 {
			if value > 100 {
				value = 100
			}
			info.Capacity = value
			validCapacity = true
		}
	}
	if okStatus {
		info.Charging = status == "Charging"
	}
	info.ExternalPower = (okStatus && status == "Charging") ||
		(chargerOnlineErr == nil && chargerOnline == "1") ||
		(okStatus && status == "Full" &&
			((chargerStatusErr == nil && chargerStatus == "Full") || (carrierErr == nil && carrier == "1")))
	info.Known = validCapacity && okStatus
	if !info.Known {
		info.Capacity = -1
	}

	if operstateErr == nil && operstate == "down" {
		info.USBKnown = true
		return info
	}
	if carrierErr == nil {
		info.USBKnown = true
		info.USBOnline = carrier == "1" && (operstateErr != nil || operstate == "up" || operstate == "unknown")
		return info
	}
	if errors.Is(carrierErr, os.ErrNotExist) {
		info.USBKnown = okCapacity || okStatus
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

func (s PowerState) String() string {
	switch s {
	case PowerActive:
		return "active"
	case PowerWirelessIdle:
		return "wireless_idle"
	case PowerDisconnectedStandby:
		return "disconnected_standby"
	case PowerLowBatterySleep:
		return "low_battery_sleep"
	default:
		return "active"
	}
}

func (p *PowerPolicy) Evaluate(now time.Time, bat BatteryInfo, connected bool, linkLabel string, lastInputAt time.Time, disconnectedSince time.Time) PowerState {
	if !bat.Known && p.state == PowerLowBatterySleep {
		// Fail closed: transient sysfs read errors must not exit low-battery sleep.
		return p.state
	}
	if bat.Known {
		if p.state == PowerLowBatterySleep {
			if bat.ExternalPower || bat.Capacity > 20 {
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
		if !bat.ExternalPower && bat.Capacity >= 0 {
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
	if connected && linkLabel != "USB" && !bat.ExternalPower && elapsedAtLeast(now, lastInputAt, 60*time.Second) {
		p.state = PowerWirelessIdle
		return p.state
	}
	p.state = PowerActive
	return p.state
}

func elapsedAtLeast(now, then time.Time, duration time.Duration) bool {
	return !then.IsZero() && now.Sub(then) >= duration
}
