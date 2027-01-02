package main

import (
	"sync"
	"time"
)

type AlertPulseKind int

const (
	AlertPulseNone AlertPulseKind = iota
	AlertPulseWait
	AlertPulseFail
)

type T3AlertTracker struct {
	mu               sync.Mutex
	now              func() time.Time
	cooldown         time.Duration
	hasBaseline      bool
	prevWaiting      int
	prevFailed       int
	prevWaitingTitle string
	lastWaitPulse    time.Time
	lastFailPulse    time.Time
	lastAnyPulse     time.Time
}

func NewT3AlertTracker() *T3AlertTracker {
	return &T3AlertTracker{now: time.Now, cooldown: 15 * time.Second}
}

func (a *T3AlertTracker) Observe(t Telemetry) AlertPulseKind {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.now == nil {
		a.now = time.Now
	}
	if a.cooldown <= 0 {
		a.cooldown = 15 * time.Second
	}
	if t.T3 == nil || !t.T3.Available {
		a.clearBaselineLocked()
		return AlertPulseNone
	}
	title := ""
	if t.T3.WaitingTitle != nil {
		title = sanitizePetTitle(*t.T3.WaitingTitle, 12)
	}
	if !a.hasBaseline {
		a.prevWaiting = t.T3.WaitingThreads
		a.prevFailed = t.T3.FailedThreads
		a.prevWaitingTitle = title
		a.hasBaseline = true
		return AlertPulseNone
	}
	failEscalated := t.T3.FailedThreads > a.prevFailed
	waitEscalated := t.T3.WaitingThreads > a.prevWaiting || (t.T3.WaitingThreads > 0 && title != "" && title != a.prevWaitingTitle)
	a.prevWaiting = t.T3.WaitingThreads
	a.prevFailed = t.T3.FailedThreads
	a.prevWaitingTitle = title
	now := a.now()
	if failEscalated {
		if a.lastFailPulse.IsZero() || now.Sub(a.lastFailPulse) >= a.cooldown {
			a.lastFailPulse, a.lastAnyPulse = now, now
			return AlertPulseFail
		}
		return AlertPulseNone
	}
	if waitEscalated {
		if a.lastAnyPulse.IsZero() || now.Sub(a.lastAnyPulse) >= a.cooldown {
			a.lastWaitPulse, a.lastAnyPulse = now, now
			return AlertPulseWait
		}
	}
	return AlertPulseNone
}

func (a *T3AlertTracker) Reset() {
	a.mu.Lock()
	a.clearBaselineLocked()
	a.mu.Unlock()
}

func (a *T3AlertTracker) clearBaselineLocked() {
	a.hasBaseline = false
	a.prevWaiting = 0
	a.prevFailed = 0
	a.prevWaitingTitle = ""
	a.lastWaitPulse = time.Time{}
	a.lastFailPulse = time.Time{}
	a.lastAnyPulse = time.Time{}
}
