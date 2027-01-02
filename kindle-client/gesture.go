package main

import (
	"math"
	"time"
)

type Message struct {
	Type            string
	DX, DY, DT      float64
	VX, VY          float64
	Hold            bool
	Button          string
	Count           int
	ClickState      int
	Direction, Name string
}
type Sender interface{ Send(Message) error }
type Clock interface{ Now() time.Time }
type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

type TouchPoint struct {
	Slot       int
	RawX, RawY int
	X, Y       int
	TrackingID int32
}

type scrollSample struct {
	x, y float64
	t    time.Time
}

type pendingMove struct {
	dx, dy, dt float64
}

type GestureEngine struct {
	sender                                          Sender
	rotate                                          int
	scale                                           float64
	pinchMode                                       string
	edgeDeadZone                                    int
	now                                             Clock
	slots                                           map[int]TouchPoint
	slotRawX, slotRawY                              map[int]int
	slotHasX, slotHasY                              map[int]bool
	currentSlot                                     int
	active                                          bool
	started                                         time.Time
	start                                           map[int]TouchPoint
	prev                                            map[int]TouchPoint
	initialCentroidX, initialCentroidY, initialDist float64
	initialSpread                                   float64
	lastPinch                                       int
	mode                                            string
	moved                                           float64
	shortcut                                        int
	shortcutStartX, shortcutStartY                  int
	graceUntil                                      time.Time
	lastTap                                         time.Time
	lastTapX, lastTapY                              int
	doubleCandidate                                 bool
	doubleTapDrag                                   bool
	dragLockEnabled                                 bool
	secondTapOfLock                                 bool
	armedDragLock                                   bool
	armedDragLockAt                                 time.Time
	dragLocked                                      bool
	dragLockActiveAt                                time.Time
	dragLockProbeUntil                              time.Time
	physPrimary, physSecondary                      bool
	physLeftDown                                    bool
	physDownAt                                      time.Time
	physMoved                                       bool
	chordStartAt                                    time.Time
	rightButtonMode                                 string
	primaryCode, secondaryCode                      uint16
	startCount                                      int
	ignored                                         bool
	exitFired                                       bool
	cooldown                                        bool
	scrollSamples                                   []scrollSample
	oneFingerSlot                                   int
	oneFingerSpeed                                  float64
	oneFingerLastAt                                 time.Time
	prevFrameAt                                     time.Time
	suppressRightClick                              bool
	lastScrollEnd                                   time.Time
	pendingMoves                                    []pendingMove
	pendingMoveUntil                                time.Time
	postScrollPending                               bool
	twoFingerStarted                                time.Time
	twoFingerHoldEligible                           bool
	scrollHold                                      bool
	stats                                           *StatsTracker
	onExit                                          func()
	onLightTap                                      func()
	onTouchStart                                    func(x, y int)
	touchStartNotified                              bool
}

func NewGestureEngine(s Sender) *GestureEngine {
	return &GestureEngine{sender: s, scale: 1.15, pinchMode: "apps", edgeDeadZone: 20, rightButtonMode: "right", primaryCode: KEY_PAGEUP, secondaryCode: KEY_PAGEDOWN, now: realClock{}, slots: map[int]TouchPoint{}, slotRawX: map[int]int{}, slotRawY: map[int]int{}, slotHasX: map[int]bool{}, slotHasY: map[int]bool{}, currentSlot: 0, shortcut: -1}
}
func (g *GestureEngine) SetPinchMode(v string) {
	if v == "zoom" {
		g.pinchMode = "zoom"
	} else {
		g.pinchMode = "apps"
	}
}
func (g *GestureEngine) SetDoubleTapDrag(v bool) { g.doubleTapDrag = v }
func (g *GestureEngine) SetDragLock(v bool)      { g.dragLockEnabled = v }
func (g *GestureEngine) SetRotation(v int) {
	g.rotate = v
	g.primaryCode, g.secondaryCode = PhysicalButtons(v)
}
func (g *GestureEngine) SetScale(v float64) {
	if v > 0 {
		g.scale = v
	}
}
func (g *GestureEngine) SetRightButtonMode(v string) {
	if v == "missionControl" {
		g.rightButtonMode = v
	} else {
		g.rightButtonMode = "right"
	}
}
func (g *GestureEngine) SetEdgeDeadZone(v int) {
	if v >= 0 {
		g.edgeDeadZone = v
	}
}

// SetThreeMode is retained as a no-op for compatibility with existing scripts.
func (g *GestureEngine) SetThreeMode(_ string) {}
func (g *GestureEngine) SetClock(c Clock) {
	if c != nil {
		g.now = c
	}
}
func (g *GestureEngine) SetExitCallback(f func())               { g.onExit = f }
func (g *GestureEngine) SetLightTapCallback(f func())           { g.onLightTap = f }
func (g *GestureEngine) SetTouchStartCallback(f func(x, y int)) { g.onTouchStart = f }
func (g *GestureEngine) SetStatsTracker(s *StatsTracker)        { g.stats = s }
func (g *GestureEngine) Reset() {
	g.slots = map[int]TouchPoint{}
	g.start = nil
	g.prev = nil
	g.active = false
	g.mode = ""
	g.cooldown = false
	g.physLeftDown = false
	g.physMoved = false
	g.startCount = 0
	g.ignored = false
	g.exitFired = false
	g.shortcut = -1
	g.scrollSamples = nil
	g.resetOneFingerState()
	g.prevFrameAt = time.Time{}
	g.suppressRightClick = false
	g.lastScrollEnd = time.Time{}
	g.pendingMoves = nil
	g.pendingMoveUntil = time.Time{}
	g.postScrollPending = false
	g.twoFingerStarted = time.Time{}
	g.twoFingerHoldEligible = false
	g.scrollHold = false
	g.secondTapOfLock = false
	g.armedDragLock = false
	g.dragLockProbeUntil = time.Time{}
	g.touchStartNotified = false
	g.releaseDragLock()
}

func (g *GestureEngine) clearTwoFingerHoldCandidate() {
	g.twoFingerStarted = time.Time{}
	g.twoFingerHoldEligible = false
}

func (g *GestureEngine) startTwoFingerHoldCandidate(now time.Time) {
	if g.physLeftDown || g.dragLocked || g.ignored || g.cooldown {
		g.clearTwoFingerHoldCandidate()
		return
	}
	g.twoFingerStarted = now
	g.twoFingerHoldEligible = true
}

func (g *GestureEngine) flushArmedDragLock() {
	if !g.armedDragLock {
		return
	}
	g.armedDragLock = false
	g.send(Message{Type: "click", Button: "left", Count: 2})
}

func (g *GestureEngine) releaseDragLock() {
	if !g.dragLocked {
		return
	}
	g.dragLocked = false
	g.dragLockProbeUntil = time.Time{}
	g.send(Message{Type: "dragEnd"})
}
func (g *GestureEngine) send(m Message) {
	if g.stats != nil {
		g.stats.RecordEvent(m)
	}
	if g.sender != nil {
		_ = g.sender.Send(m)
	}
}

func (g *GestureEngine) resetOneFingerState() {
	g.oneFingerSlot = -1
	g.oneFingerSpeed = 0
	g.oneFingerLastAt = time.Time{}
}

func (g *GestureEngine) seedOneFinger(p TouchPoint, now time.Time) {
	g.oneFingerSlot = p.Slot
	g.oneFingerSpeed = 0
	g.oneFingerLastAt = now
}

func (g *GestureEngine) updateOneFinger(p, previous TouchPoint, now time.Time) (float64, float64) {
	if g.oneFingerSlot != p.Slot {
		g.seedOneFinger(p, now)
		return float64(p.X - previous.X), float64(p.Y - previous.Y)
	}
	rawDX := float64(p.X - previous.X)
	rawDY := float64(p.Y - previous.Y)
	dt := now.Sub(g.oneFingerLastAt)
	if dt <= 0 || dt > 80*time.Millisecond {
		// A slot switch or long pause starts a fresh speed estimate while
		// preserving the current raw incremental movement.
		g.seedOneFinger(p, now)
		return rawDX, rawDY
	}
	if rawDX != 0 || rawDY != 0 {
		instant := math.Hypot(rawDX, rawDY) / dt.Seconds()
		if g.oneFingerSpeed == 0 {
			g.oneFingerSpeed = instant
		} else {
			g.oneFingerSpeed = 0.35*instant + 0.65*g.oneFingerSpeed
		}
	} else {
		g.oneFingerSpeed *= 0.65
		if g.oneFingerSpeed < 1.0 {
			g.oneFingerSpeed = 0
		}
	}
	g.oneFingerLastAt = now
	return rawDX, rawDY
}
func (g *GestureEngine) ProcessEvent(e InputEvent) {
	if g.slotRawX == nil {
		g.slotRawX = map[int]int{}
		g.slotRawY = map[int]int{}
		g.slotHasX = map[int]bool{}
		g.slotHasY = map[int]bool{}
	}
	switch e.Type {
	case EV_ABS:
		switch e.Code {
		case ABS_MT_SLOT:
			g.currentSlot = int(e.Value)
			return
		case ABS_MT_TRACKING_ID:
			if e.Value < 0 {
				// Per Linux MT Protocol B, preserve slotRawX/slotRawY across lifts because
				// the kernel omits unchanged axes on the next touch in the same slot.
				delete(g.slots, g.currentSlot)
			} else {
				p := g.slots[g.currentSlot]
				p.Slot = g.currentSlot
				p.TrackingID = e.Value
				if g.slotHasX[g.currentSlot] {
					p.RawX = g.slotRawX[g.currentSlot]
				}
				if g.slotHasY[g.currentSlot] {
					p.RawY = g.slotRawY[g.currentSlot]
				}
				g.slots[g.currentSlot] = p
			}
		case ABS_MT_POSITION_X:
			v := int(e.Value)
			g.slotRawX[g.currentSlot] = v
			g.slotHasX[g.currentSlot] = true
			if p, ok := g.slots[g.currentSlot]; ok {
				p.RawX = v
				g.slots[g.currentSlot] = p
			}
		case ABS_MT_POSITION_Y:
			v := int(e.Value)
			g.slotRawY[g.currentSlot] = v
			g.slotHasY[g.currentSlot] = true
			if p, ok := g.slots[g.currentSlot]; ok {
				p.RawY = v
				g.slots[g.currentSlot] = p
			}
		}
	case EV_SYN:
		switch e.Code {
		case SYN_REPORT:
			g.frame()
		case SYN_DROPPED:
			if g.stats != nil {
				g.stats.RecordCounter("syn_drop")
				g.stats.RecordStrokeEnd()
			}
			g.slots = map[int]TouchPoint{}
			g.slotRawX = map[int]int{}
			g.slotRawY = map[int]int{}
			g.slotHasX = map[int]bool{}
			g.slotHasY = map[int]bool{}
			g.Reset()
			g.send(Message{Type: "cancel"})
		}
	}
}
func copyPoints(in map[int]TouchPoint) map[int]TouchPoint {
	out := make(map[int]TouchPoint, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
func (g *GestureEngine) orientedPoints(in map[int]TouchPoint) map[int]TouchPoint {
	out := make(map[int]TouchPoint, len(in))
	for slot, p := range in {
		if !g.slotHasX[slot] || !g.slotHasY[slot] {
			continue
		}
		p.Slot = slot
		p.X, p.Y, _, _ = Transform(p.RawX, p.RawY, g.rotate)
		out[slot] = p
	}
	return out
}
func centroid(m map[int]TouchPoint) (float64, float64) {
	var x, y float64
	for _, p := range m {
		x += float64(p.X)
		y += float64(p.Y)
	}
	if len(m) == 0 {
		return 0, 0
	}
	return x / float64(len(m)), y / float64(len(m))
}
func spreadRadius(m map[int]TouchPoint) float64 {
	if len(m) < 2 {
		return 0
	}
	cx, cy := centroid(m)
	var sum float64
	for _, p := range m {
		sum += math.Hypot(float64(p.X)-cx, float64(p.Y)-cy)
	}
	return sum / float64(len(m))
}
func pairDist(m map[int]TouchPoint) float64 {
	if len(m) < 2 {
		return 0
	}
	var a, b TouchPoint
	i := 0
	for _, p := range m {
		if i == 0 {
			a = p
		} else {
			b = p
		}
		i++
		if i == 2 {
			break
		}
	}
	return math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y))
}

const shortcutLightZone = 4

func (g *GestureEngine) shortcutFor(m map[int]TouchPoint) (int, bool) {
	if len(m) != 1 {
		return -1, false
	}
	for _, p := range m {
		x, y, w, _ := Transform(p.RawX, p.RawY, g.rotate)
		if y < 84 && x >= w/2-160 && x <= w/2+160 {
			return shortcutLightZone, true
		}
	}
	return -1, false
}
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func (g *GestureEngine) frame() {
	n := len(g.slots)
	prevCount := len(g.prev)
	now := g.now.Now()
	if g.stats != nil {
		g.stats.RecordFrame(now)
	}
	current := g.orientedPoints(g.slots)
	if !g.active && n > 0 {
		g.touchStartNotified = false
	}
	if n == 0 {
		g.touchStartNotified = false
	}
	if n > 0 && !g.touchStartNotified && len(current) > 0 && g.onTouchStart != nil {
		cx, cy := centroid(current)
		g.touchStartNotified = true
		g.onTouchStart(int(math.Round(cx)), int(math.Round(cy)))
	}

	startedThisFrame := false
	if !g.active && n > 0 {
		startedThisFrame = true
		g.active = true
		g.startCount = n
		g.started = now
		g.start = copyPoints(current)
		g.prev = copyPoints(current)
		g.moved = 0
		g.mode = ""
		g.lastPinch = 0
		g.initialCentroidX, g.initialCentroidY = centroid(current)
		g.initialDist = pairDist(current)
		g.initialSpread = spreadRadius(current)
		g.graceUntil = now.Add(35 * time.Millisecond)
		g.shortcut = -1
		g.ignored = false
		g.scrollSamples = nil
		g.suppressRightClick = false
		g.pendingMoves = nil
		g.pendingMoveUntil = time.Time{}
		g.postScrollPending = false
		g.clearTwoFingerHoldCandidate()
		g.scrollHold = false
		g.resetOneFingerState()
		if n == 1 {
			for _, p := range current {
				g.seedOneFinger(p, now)
			}
		}
		if !g.physLeftDown && !g.dragLocked && !g.lastScrollEnd.IsZero() {
			if sinceScroll := now.Sub(g.lastScrollEnd); sinceScroll >= 0 && sinceScroll <= 2500*time.Millisecond {
				g.send(Message{Type: "cancel"})
			}
		}
		if z, ok := g.shortcutFor(current); ok {
			g.shortcut = z
			for _, p := range current {
				g.shortcutStartX, g.shortcutStartY = p.X, p.Y
			}
		}
		if g.shortcut < 0 && g.edgeDeadZone > 0 {
			for _, p := range current {
				_, _, w, h := Transform(p.RawX, p.RawY, g.rotate)
				if p.X < g.edgeDeadZone || p.X >= w-g.edgeDeadZone || p.Y < g.edgeDeadZone || p.Y >= h-g.edgeDeadZone {
					g.ignored = true
				}
			}
		}
		if n == 2 {
			g.startTwoFingerHoldCandidate(now)
		}

		g.secondTapOfLock = false
		g.dragLockProbeUntil = time.Time{}
		if g.dragLocked {
			if n >= 2 || g.shortcut >= 0 {
				g.releaseDragLock()
			} else {
				g.dragLockActiveAt = now
				g.dragLockProbeUntil = now.Add(75 * time.Millisecond)
			}
		} else if g.armedDragLock {
			if n >= 2 || g.shortcut >= 0 || now.Sub(g.armedDragLockAt) > 450*time.Millisecond {
				g.flushArmedDragLock()
			}
		} else if g.dragLockEnabled && n == 1 && g.shortcut < 0 && !g.cooldown && !g.lastTap.IsZero() && now.Sub(g.lastTap) <= 260*time.Millisecond {
			var p TouchPoint
			for _, v := range current {
				p = v
			}
			if math.Hypot(float64(p.X-g.lastTapX), float64(p.Y-g.lastTapY)) <= 55 {
				g.secondTapOfLock = true
			}
		}

		if !g.dragLockEnabled && len(current) == 1 && !g.cooldown && !g.lastTap.IsZero() && now.Sub(g.lastTap) < 260*time.Millisecond {
			var p TouchPoint
			for _, v := range current {
				p = v
			}
			g.doubleCandidate = math.Hypot(float64(p.X-g.lastTapX), float64(p.Y-g.lastTapY)) <= 45
		} else {
			g.doubleCandidate = false
		}

		if n == 1 && !g.physLeftDown && !g.dragLocked && !g.armedDragLock && !(g.doubleTapDrag && g.doubleCandidate) {
			if !g.lastScrollEnd.IsZero() {
				if sinceScroll := now.Sub(g.lastScrollEnd); sinceScroll >= 0 && sinceScroll <= 800*time.Millisecond {
					g.postScrollPending = true
					g.pendingMoveUntil = now.Add(80 * time.Millisecond)
				}
			}
			if g.pendingMoveUntil.IsZero() {
				g.pendingMoveUntil = now.Add(35 * time.Millisecond)
			}
		}
	}

	if g.active && !startedThisFrame && n > prevCount {
		dropPendingMoves := func() {
			if len(g.pendingMoves) > 0 {
				g.pendingMoves = nil
				if g.stats != nil {
					g.stats.RecordCounter("pre2f_drop")
				}
			}
			g.pendingMoveUntil = time.Time{}
			g.postScrollPending = false
		}
		if g.dragLocked && n >= 2 {
			dropPendingMoves()
			if n == 2 && g.stats != nil {
				g.stats.RecordCounter("rclick_rebase")
			}
			g.releaseDragLock()
			g.mode = ""
			g.cooldown = false
			g.started = now
			g.startCount = max(g.startCount, n)
			g.start = copyPoints(current)
			g.prev = copyPoints(current)
			g.initialCentroidX, g.initialCentroidY = centroid(current)
			g.initialDist = pairDist(current)
			g.initialSpread = spreadRadius(current)
			g.moved = 0
			g.shortcut = -1
			g.doubleCandidate = false
			g.secondTapOfLock = false
			g.scrollSamples = nil
			g.resetOneFingerState()
			if n == 2 {
				g.startTwoFingerHoldCandidate(now)
			}
		} else if !g.cooldown && (g.mode == "" || (g.mode == "move" && now.Sub(g.started) <= 120*time.Millisecond && g.moved < 35 && g.oneFingerSpeed < 800)) {
			dropPendingMoves()
			if g.mode == "move" && n == 2 && g.stats != nil {
				g.stats.RecordCounter("rclick_rebase")
			}
			// Keep tiny staggered landings (<=19px) eligible for right-click, while
			// preventing a larger committed cursor move (20..34px) from firing an
			// unexpected right-click if the user lifts without scrolling.
			if g.mode == "move" && g.moved >= 20 {
				g.suppressRightClick = true
			}
			g.flushArmedDragLock()
			g.mode = ""
			g.startCount = max(g.startCount, n)
			g.start = copyPoints(current)
			g.prev = copyPoints(current)
			g.initialCentroidX, g.initialCentroidY = centroid(current)
			g.initialDist = pairDist(current)
			g.initialSpread = spreadRadius(current)
			g.moved = 0
			g.shortcut = -1
			g.doubleCandidate = false
			g.secondTapOfLock = false
			g.scrollSamples = nil
			g.resetOneFingerState()
			if n == 2 {
				g.startTwoFingerHoldCandidate(now)
			}
		} else if !g.cooldown && g.mode == "move" && n == 2 {
			dropPendingMoves()
			// A late second finger joins an already committed cursor move. Rebase
			// the gesture as a two-finger scroll and suppress right-click on lift.
			if g.stats != nil {
				g.stats.RecordCounter("rclick_rebase")
			}
			g.mode = ""
			g.suppressRightClick = true
			g.startCount = 2
			g.start = copyPoints(current)
			g.prev = copyPoints(current)
			g.initialCentroidX, g.initialCentroidY = centroid(current)
			g.initialDist = pairDist(current)
			g.initialSpread = spreadRadius(current)
			g.moved = 0
			g.shortcut = -1
			g.doubleCandidate = false
			g.secondTapOfLock = false
			g.scrollSamples = nil
			g.resetOneFingerState()
			g.startTwoFingerHoldCandidate(now)
		}
	}
	if g.active && g.mode != "scroll" && n != 2 {
		g.clearTwoFingerHoldCandidate()
	}
	if g.active && (g.physLeftDown || g.dragLocked || g.ignored || g.cooldown) {
		g.clearTwoFingerHoldCandidate()
	}
	if g.active && n != 1 {
		g.resetOneFingerState()
	}

	if g.active {
		g.update(now, current)
	}
	if n == 0 && g.active {
		g.finish(now)
	}
	if g.active {
		g.prev = copyPoints(current)
		g.prevFrameAt = now
	} else {
		g.prev = nil
		g.prevFrameAt = time.Time{}
	}
}
func (g *GestureEngine) moveDT(now time.Time) float64 {
	dt := now.Sub(g.prevFrameAt).Seconds()
	if g.prevFrameAt.IsZero() || !g.prevFrameAt.Before(now) {
		dt = 0.016
	}
	if dt < 0.004 {
		dt = 0.004
	}
	if dt > 0.25 {
		dt = 0.25
	}
	return dt
}
func (g *GestureEngine) startPoint() TouchPoint {
	for _, p := range g.start {
		return p
	}
	return TouchPoint{}
}

func (g *GestureEngine) update(now time.Time, current map[int]TouchPoint) {
	n := len(current)
	if n == 0 || g.cooldown {
		return
	}
	if n < g.startCount && g.mode == "" {
		return
	}
	cx, cy := centroid(current)
	dx := cx - g.initialCentroidX
	dy := cy - g.initialCentroidY
	travel := math.Hypot(dx, dy)
	if travel > g.moved {
		g.moved = travel
	}
	if g.ignored {
		return
	}
	if g.shortcut >= 0 {
		for _, p := range current {
			if math.Hypot(float64(p.X-g.shortcutStartX), float64(p.Y-g.shortcutStartY)) >= 35 {
				g.shortcut = -1
			}
			break
		}
		return
	}
	switch n {
	case 1:
		if g.startCount >= 2 && g.mode == "" {
			return
		}
		var p TouchPoint
		for _, v := range current {
			p = v
		}
		sp, ok := g.prev[p.Slot]
		if !ok {
			g.seedOneFinger(p, now)
			return
		}
		ddx, ddy := p.X-sp.X, p.Y-sp.Y
		// Reject physically impossible single-frame coordinate teleports (>350px ≈ 30mm in one frame).
		if math.Abs(float64(ddx)) > 350 || math.Abs(float64(ddy)) > 350 {
			if g.stats != nil {
				g.stats.RecordCounter("spike_drop")
			}
			g.seedOneFinger(p, now)
			return
		}
		fdx, fdy := g.updateOneFinger(p, sp, now)
		if g.dragLocked {
			if now.Before(g.dragLockProbeUntil) {
				return
			}
			if g.mode != "dragLockMove" && g.moved >= 8 {
				g.mode = "dragLockMove"
				g.seedOneFinger(p, now)
			}
			if g.mode == "dragLockMove" && (fdx != 0 || fdy != 0) {
				dt := g.moveDT(now)
				ds := g.scale * 0.65
				g.dragLockActiveAt = now
				g.send(Message{Type: "dragMove", DX: fdx * ds, DY: fdy * ds, DT: dt})
			}
			return
		}
		elapsed := now.Sub(g.started)
		moveThreshold := 18.0
		if elapsed < 160*time.Millisecond {
			v := g.oneFingerSpeed
			switch {
			case v <= 220:
				moveThreshold = 18.0
			case v < 500:
				moveThreshold = 18.0 - 6.0*(v-220.0)/280.0
			default:
				moveThreshold = 12.0
			}
		} else {
			moveThreshold = 8.0
		}
		if now.Before(g.graceUntil) && g.moved < 10 {
			return
		}
		if g.physLeftDown {
			if g.mode != "physDrag" {
				g.seedOneFinger(p, now)
			}
			g.mode = "physDrag"
			if fdx != 0 || fdy != 0 {
				dt := g.moveDT(now)
				g.send(Message{Type: "dragMove", DX: fdx * g.scale, DY: fdy * g.scale, DT: dt})
			}
			return
		}
		if g.armedDragLock {
			if g.moved >= 8 {
				g.armedDragLock = false
				g.dragLocked = true
				if g.stats != nil {
					g.stats.RecordCounter("drag_lock")
				}
				g.dragLockActiveAt = now
				g.mode = "dragLockMove"
				g.seedOneFinger(p, now)
				g.send(Message{Type: "dragStart", Button: "left", ClickState: 1})
				if fdx != 0 || fdy != 0 {
					dt := g.moveDT(now)
					ds := g.scale * 0.65
					g.send(Message{Type: "dragMove", DX: fdx * ds, DY: fdy * ds, DT: dt})
				}
			}
			return
		}
		if g.dragLockEnabled && g.secondTapOfLock {
			if g.moved < moveThreshold {
				return
			}
			// Tap 1 + slide is always a normal cursor move (never accidental drag).
			g.secondTapOfLock = false
		}
		if g.doubleTapDrag && g.doubleCandidate && g.moved >= 10 {
			if g.mode != "drag" {
				g.mode = "drag"
				g.seedOneFinger(p, now)
				g.send(Message{Type: "dragStart", Button: "left"})
			}
			if fdx != 0 || fdy != 0 {
				dt := g.moveDT(now)
				g.send(Message{Type: "dragMove", DX: fdx * g.scale, DY: fdy * g.scale, DT: dt})
			}
			return
		}
		if g.mode == "" && g.moved >= moveThreshold {
			if elapsed < 160*time.Millisecond && g.stats != nil {
				g.stats.RecordCounter("tap_shield_break")
			}
			g.mode = "move"
		}
		if g.mode == "move" {
			if !g.pendingMoveUntil.IsZero() && now.Before(g.pendingMoveUntil) {
				if fdx != 0 || fdy != 0 {
					g.pendingMoves = append(g.pendingMoves, pendingMove{dx: fdx * g.scale, dy: fdy * g.scale, dt: g.moveDT(now)})
				}
			} else {
				for _, m := range g.pendingMoves {
					g.send(Message{Type: "move", DX: m.dx, DY: m.dy, DT: m.dt})
				}
				g.pendingMoves = nil
				if fdx != 0 || fdy != 0 {
					dt := g.moveDT(now)
					g.send(Message{Type: "move", DX: fdx * g.scale, DY: fdy * g.scale, DT: dt})
				}
			}
		}
	case 2:
		if g.startCount >= 3 && g.mode == "" {
			return
		}
		if g.mode == "" {
			if g.pinchMode == "apps" {
				spreadDelta := spreadRadius(current) - g.initialSpread
				if spreadDelta < -35 && math.Abs(spreadDelta)*2 > 1.3*travel {
					g.mode = "pinch"
					g.clearTwoFingerHoldCandidate()
					g.send(Message{Type: "gesture", Name: "launchpad"})
					g.cooldown = true
					return
				}
				if spreadDelta > 40 && math.Abs(spreadDelta)*2 > 1.3*travel {
					g.mode = "pinch"
					g.clearTwoFingerHoldCandidate()
					g.send(Message{Type: "gesture", Name: "showDesktop"})
					g.cooldown = true
					return
				}
			} else {
				d := pairDist(current)
				if math.Abs(d-g.initialDist) > 50 && math.Abs(d-g.initialDist) > 1.3*travel {
					g.mode = "pinch"
					g.clearTwoFingerHoldCandidate()
				}
			}
			if g.mode == "" && travel > 12 {
				elapsed2F := now.Sub(g.twoFingerStarted)
				isHold := g.twoFingerHoldEligible && !g.twoFingerStarted.IsZero() && elapsed2F >= 200*time.Millisecond
				g.scrollHold = isHold
				if isHold {
					g.suppressRightClick = true
					if g.stats != nil {
						g.stats.RecordCounter("hold_select")
					}
				}
				g.mode = "scroll"
				pcx, pcy := centroid(g.prev)
				prevT := g.prevFrameAt
				if prevT.IsZero() || !prevT.Before(now) {
					prevT = now.Add(-16 * time.Millisecond)
				}
				g.scrollSamples = []scrollSample{{x: pcx, y: pcy, t: prevT}}
				g.send(Message{Type: "scrollStart", Hold: isHold})
			}
		}
		if g.mode == "scroll" {
			if len(g.prev) != 2 {
				g.scrollSamples = []scrollSample{{x: cx, y: cy, t: now}}
				if g.stats != nil {
					g.stats.RecordCounter("scroll_rejoin")
				}
				return
			}
			pcx, pcy := centroid(g.prev)
			dx, dy := cx-pcx, cy-pcy
			if math.Abs(dx) > 350 || math.Abs(dy) > 350 {
				if g.stats != nil {
					g.stats.RecordCounter("spike_drop")
				}
				g.scrollSamples = []scrollSample{{x: cx, y: cy, t: now}}
				return
			}
			ss := g.scale * 0.65
			g.send(Message{Type: "scrollMove", DX: dx * ss, DY: dy * ss})
			g.scrollSamples = append(g.scrollSamples, scrollSample{x: cx, y: cy, t: now})
			g.trimScrollSamples(now)
		}
		if g.mode == "pinch" && g.pinchMode == "zoom" {
			d := pairDist(current)
			delta := d - g.initialDist
			step := int(math.Abs(delta) / 60)
			if step > g.lastPinch {
				dir := "out"
				if delta < 0 {
					dir = "in"
				}
				for i := g.lastPinch; i < step; i++ {
					g.send(Message{Type: "pinch", Direction: dir})
				}
				g.lastPinch = step
			}
		}
	case 3:
		if g.mode == "" && g.pinchMode == "apps" {
			spreadDelta := spreadRadius(current) - g.initialSpread
			if spreadDelta < -35 && math.Abs(spreadDelta)*2 > 1.3*travel {
				g.mode = "pinch"
				g.send(Message{Type: "gesture", Name: "launchpad"})
				g.cooldown = true
				return
			}
			if spreadDelta > 40 && math.Abs(spreadDelta)*2 > 1.3*travel {
				g.mode = "pinch"
				g.send(Message{Type: "gesture", Name: "showDesktop"})
				g.cooldown = true
				return
			}
		}
	}
}
func (g *GestureEngine) trimScrollSamples(now time.Time) {
	cutoff := now.Add(-100 * time.Millisecond)
	first := 0
	for first < len(g.scrollSamples) && g.scrollSamples[first].t.Before(cutoff) {
		first++
	}
	if first > 0 {
		g.scrollSamples = append([]scrollSample(nil), g.scrollSamples[first:]...)
	}
}

func (g *GestureEngine) finish(now time.Time) {
	if g.ignored {
		g.resetAfterAllUp()
		return
	}
	n := len(g.start)
	if g.shortcut >= 0 && now.Sub(g.started) < 350*time.Millisecond && g.moved < 35 {
		if g.stats != nil {
			g.stats.RecordShortcut()
		}
		if g.shortcut == shortcutLightZone && g.onLightTap != nil {
			g.onLightTap()
		}
		g.resetAfterAllUp()
		return
	}
	if g.mode == "scroll" {
		vx, vy := g.velocity(now)
		ss := g.scale * 0.65
		g.send(Message{Type: "scrollEnd", VX: vx * ss, VY: vy * ss})
		if !g.scrollHold {
			g.lastScrollEnd = now
		}
	}
	if g.mode == "move" && len(g.pendingMoves) > 0 {
		if g.postScrollPending {
			g.pendingMoves = nil
			if g.stats != nil {
				g.stats.RecordCounter("pre2f_drop")
			}
		} else {
			for _, m := range g.pendingMoves {
				g.send(Message{Type: "move", DX: m.dx, DY: m.dy, DT: m.dt})
			}
			g.pendingMoves = nil
		}
	}
	if g.mode == "drag" {
		g.send(Message{Type: "dragEnd"})
	}
	// A physDrag is owned by the physical button. Do not release it when a
	// finger lifts; the button release below is the only dragEnd for it.
	if g.mode == "pinch" || g.mode == "drag" {
		g.cooldown = true
	}
	elapsed := now.Sub(g.started)
	isCleanTap := g.mode == "" && elapsed < 340*time.Millisecond && g.moved < 26

	if g.dragLocked {
		if g.mode == "dragLockMove" {
			g.dragLockActiveAt = now
		} else if n == 1 && isCleanTap {
			// Single tap while drag-locked cleanly releases left button without deselecting text.
			g.releaseDragLock()
		}
		g.resetAfterAllUp()
		return
	}
	if g.armedDragLock {
		if n == 1 && isCleanTap {
			// 3rd quick tap -> native triple-click (select paragraph).
			g.armedDragLock = false
			g.send(Message{Type: "click", Button: "left", Count: 3})
		}
		g.resetAfterAllUp()
		return
	}
	if g.dragLockEnabled && g.secondTapOfLock {
		g.secondTapOfLock = false
		if n == 1 && isCleanTap {
			// 2 quick taps (Tap 1 emitted click=1 immediately, Tap 2 lifted cleanly)
			// -> arm drag-lock for next slide (or emit double-click if idle 450ms).
			g.armedDragLock = true
			g.armedDragLockAt = now
			g.lastTap = time.Time{}
		}
		g.resetAfterAllUp()
		return
	}
	if n == 1 && isCleanTap {
		if g.stats != nil {
			g.stats.RecordTap(elapsed, g.moved)
		}
		// Always emit single-tap immediately (0ms latency).
		g.send(Message{Type: "click", Button: "left", Count: 1})
		g.lastTap = now
		for _, p := range g.start {
			g.lastTapX, g.lastTapY = p.X, p.Y
		}
	}
	if g.mode == "" && g.startCount == 2 && !g.suppressRightClick && now.Sub(g.started) < 320*time.Millisecond && g.moved < 28 {
		g.send(Message{Type: "click", Button: "right", Count: 1})
	} else if g.mode == "" && g.startCount == 2 && !g.suppressRightClick && g.stats != nil {
		g.stats.RecordUntappedLiftFor(2)
	}
	if g.mode == "" && g.startCount == 3 && now.Sub(g.started) < 300*time.Millisecond && g.moved < 28 {
		g.send(Message{Type: "click", Button: "middle", Count: 1})
	} else if g.mode == "" && g.startCount == 3 && g.stats != nil {
		g.stats.RecordUntappedLiftFor(3)
	}
	if g.mode == "" && g.startCount == 1 && !isCleanTap && g.stats != nil {
		g.stats.RecordUntappedLiftFor(1)
	}
	g.resetAfterAllUp()
}
func (g *GestureEngine) resetAfterAllUp() {
	if g.stats != nil {
		g.stats.RecordStrokeEnd()
	}
	g.active = false
	g.cooldown = false
	g.mode = ""
	g.startCount = 0
	g.ignored = false
	g.shortcut = -1
	g.scrollSamples = nil
	g.suppressRightClick = false
	g.pendingMoves = nil
	g.pendingMoveUntil = time.Time{}
	g.postScrollPending = false
	g.clearTwoFingerHoldCandidate()
	g.scrollHold = false
	g.resetOneFingerState()
	g.dragLockProbeUntil = time.Time{}
}
func (g *GestureEngine) velocity(now time.Time) (float64, float64) {
	g.trimScrollSamples(now)
	if len(g.scrollSamples) < 2 {
		return 0, 0
	}
	var vx, vy, weights float64
	for i := 1; i < len(g.scrollSamples); i++ {
		a, b := g.scrollSamples[i-1], g.scrollSamples[i]
		dt := b.t.Sub(a.t).Seconds()
		if dt < 0.004 {
			dt = 0.004
		}
		x, y := (b.x-a.x)/dt, (b.y-a.y)/dt
		const maxVelocity = 5000.0
		if x > maxVelocity {
			x = maxVelocity
		}
		if x < -maxVelocity {
			x = -maxVelocity
		}
		if y > maxVelocity {
			y = maxVelocity
		}
		if y < -maxVelocity {
			y = -maxVelocity
		}
		weight := float64(i)
		vx += x * weight
		vy += y * weight
		weights += weight
	}
	if weights == 0 {
		return 0, 0
	}
	vx /= weights
	vy /= weights
	return vx, vy
}
func (g *GestureEngine) exit() {
	if g.exitFired {
		return
	}
	g.exitFired = true
	g.send(Message{Type: "cancel"})
	if g.onExit != nil {
		g.onExit()
	}
}
func (g *GestureEngine) ProcessKeyEvent(e InputEvent) {
	if e.Type != EV_KEY || (e.Code != g.primaryCode && e.Code != g.secondaryCode) {
		return
	}
	now := g.now.Now()
	down := e.Value != 0
	if down {
		g.flushArmedDragLock()
		g.releaseDragLock()
	}
	if e.Code == g.primaryCode {
		if down && !g.physPrimary {
			g.physPrimary = true
			g.physDownAt = now
			g.physMoved = false
			g.physLeftDown = !g.physSecondary
			if g.physLeftDown {
				g.send(Message{Type: "dragStart", Button: "left"})
			}
			if g.physSecondary {
				g.chordStartAt = now
			}
		} else if !down && g.physPrimary {
			g.physPrimary = false
			if g.physLeftDown {
				g.send(Message{Type: "dragEnd"})
				g.physLeftDown = false
			}
			g.chordStartAt = time.Time{}
		}
	} else {
		if down && !g.physSecondary {
			g.physSecondary = true
			if g.physPrimary {
				g.chordStartAt = now
			} else if g.rightButtonMode == "missionControl" {
				g.send(Message{Type: "gesture", Name: "missionControl"})
			} else {
				g.send(Message{Type: "click", Button: "right", Count: 1})
			}
		} else if !down {
			g.physSecondary = false
			g.chordStartAt = time.Time{}
		}
	}
	g.checkExitChord(now)
}
func (g *GestureEngine) checkExitChord(now time.Time) {
	if g.physPrimary && g.physSecondary && g.chordStartAt.IsZero() {
		g.chordStartAt = now
	}
	if g.physPrimary && g.physSecondary && !g.exitFired && !g.chordStartAt.IsZero() && now.Sub(g.chordStartAt) >= 1200*time.Millisecond {
		g.exit()
	}
}
func (g *GestureEngine) NeedsTimer() bool {
	return g.armedDragLock || g.dragLocked || (g.physPrimary && g.physSecondary && !g.exitFired)
}

func (g *GestureEngine) CheckTimers() {
	now := g.now.Now()
	g.checkExitChord(now)
	if g.armedDragLock && !g.active && now.Sub(g.armedDragLockAt) >= 450*time.Millisecond {
		g.flushArmedDragLock()
	}
	if g.dragLocked && !g.active && now.Sub(g.dragLockActiveAt) >= 8*time.Second {
		if g.stats != nil {
			g.stats.RecordCounter("drag_lock_timeout")
		}
		g.releaseDragLock()
	}
}
