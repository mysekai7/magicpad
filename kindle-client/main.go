package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

type messageSender struct{ ws *WSClient }

func (m messageSender) Send(v Message) error { return m.ws.Send(v) }

func main() {
	host := flag.String("host", "192.168.15.201", "")
	port := flag.Int("port", 8765, "")
	token := flag.String("token", "", "")
	tokenFile := flag.String("token-file", "/mnt/us/extensions/magicpad/token", "")
	rotate := flag.Int("rotate", 90, "")
	scale := flag.Float64("scale", 1.15, "")
	doubleTapDrag := flag.Bool("double-tap-drag", false, "")
	dragLock := flag.Bool("drag-lock", false, "")
	three := flag.String("three", "swipe", "")
	pinchMode := flag.String("pinch", "apps", "")
	touchDev := flag.String("touch-dev", "", "")
	keysDev := flag.String("keys-dev", "", "")
	noDisplay := flag.Bool("no-display", false, "")
	noPet := flag.Bool("no-pet", false, "")
	noAlertPulse := flag.Bool("no-alert-pulse", false, "")
	rightBtn := flag.String("right-btn", "right", "")
	tzOffset := flag.Int("tz-offset", 8, "")
	lightMode := flag.String("light", "low", "")
	lightFile := flag.String("light-file", "/mnt/us/extensions/magicpad/light_mode", "")
	debugStats := flag.Bool("debug-stats", false, "")
	logFile := flag.String("log-file", "", "")
	flag.Parse()
	lifecycle, err := NewLifecycleLogger(*logFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lifecycle log open failed:", err)
		return
	}
	lifecycle.Start(*rotate)
	stopReason := "return"
	defer func() { lifecycle.Stop(stopReason) }()
	var stats *StatsTracker
	defer func() {
		if stats != nil {
			if summary, ok := stats.SummaryIfChanged(); ok {
				lifecycle.Stats(summary)
			}
		}
	}()
	if *token == "" {
		if b, e := os.ReadFile(*tokenFile); e == nil {
			*token = strings.TrimSpace(string(b))
		}
	}
	if !*noDisplay {
		// Repair the Kindle UI first if a previous process died while awesome or
		// pillow was paused, then establish the active baseline below.
		_ = exec.Command("killall", "-CONT", "awesome").Run()
		_ = exec.Command("lipc-set-prop", "com.lab126.pillow", "disableEnablePillow", "enable").Run()
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "0").Run()
		_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "1").Run()
		_ = exec.Command("lipc-set-prop", "com.lab126.pillow", "disableEnablePillow", "disable").Run()
		_ = exec.Command("killall", "-STOP", "awesome").Run()
		defer func() {
			_ = exec.Command("killall", "-CONT", "awesome").Run()
			_ = exec.Command("lipc-set-prop", "com.lab126.pillow", "disableEnablePillow", "enable").Run()
			_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "0").Run()
		}()
	}

	frontlight := NewFrontlightController(ParseLightMode(*lightMode), *lightFile, !*noDisplay)
	frontlight.Start()
	defer frontlight.Restore()

	// Serialize Kindle powerd/lipc shell calls off the touch event loop so waking
	// from idle never stalls gesture delivery, while draining cleanly before exit.
	type sysPowerAction struct {
		next     PowerState
		previous PowerState
	}
	sysPowerCh := make(chan sysPowerAction, 8)
	sysPowerDone := make(chan struct{})
	go func() {
		defer close(sysPowerDone)
		for act := range sysPowerCh {
			allowPulse := act.next == PowerActive || act.next == PowerWirelessIdle
			switch act.next {
			case PowerActive:
				if !*noDisplay && act.previous == PowerLowBatterySleep {
					_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "1").Run()
					_ = exec.Command("lipc-set-prop", "com.lab126.pillow", "disableEnablePillow", "disable").Run()
					_ = exec.Command("killall", "-STOP", "awesome").Run()
				}
				frontlight.SetPowerPolicy(false, allowPulse)
			case PowerWirelessIdle, PowerDisconnectedStandby:
				frontlight.SetPowerPolicy(true, allowPulse)
			case PowerLowBatterySleep:
				frontlight.SetPowerPolicy(true, allowPulse)
				if !*noDisplay {
					_ = exec.Command("killall", "-CONT", "awesome").Run()
					_ = exec.Command("lipc-set-prop", "com.lab126.pillow", "disableEnablePillow", "enable").Run()
					_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "0").Run()
				}
			}
		}
	}()
	defer func() {
		close(sysPowerCh)
		<-sysPowerDone
	}()

	ws := NewWSClient(*host, *port, *token)
	powerReader := NewSysfsPowerReader("")
	ws.SetUSBOnlineFunc(func() bool {
		info := powerReader.Read()
		return !info.USBKnown || info.USBOnline
	})
	bat := powerReader.Read()
	display := NewDisplay(!*noDisplay)
	display.SetPetEnabled(!*noPet)
	display.SetTZOffsetHours(*tzOffset)
	display.SetThreeMode(*three)
	display.SetLightMode(frontlight.Mode())
	display.SetBattery(bat)
	display.Start(*rotate)
	defer display.Stop()
	if *debugStats {
		stats = NewStatsTracker(io.Discard)
	}
	linkCh := make(chan linkEvent, 8)
	ws.SetLinkCallback(func(connected bool, label string) {
		enqueueLinkEvent(linkCh, linkEvent{connected: connected, label: label})
	})
	telemetryCh := make(chan Telemetry, 8)
	ws.SetTelemetryCallback(func(t Telemetry) {
		select {
		case telemetryCh <- t:
		default:
			select {
			case <-telemetryCh:
			default:
			}
			select {
			case telemetryCh <- t:
			default:
			}
		}
	})
	alertTracker := NewT3AlertTracker()
	eng := NewGestureEngine(messageSender{ws})
	eng.SetRotation(*rotate)
	eng.SetScale(*scale)
	eng.SetDoubleTapDrag(*doubleTapDrag)
	eng.SetDragLock(*dragLock)
	eng.SetThreeMode(*three)
	eng.SetPinchMode(*pinchMode)
	eng.SetRightButtonMode(*rightBtn)
	eng.SetStatsTracker(stats)
	var lastTouchX int
	var hasTouchX bool
	eng.SetTouchStartCallback(func(x, y int) {
		lastTouchX = x
		hasTouchX = true
	})

	touchCh := make(chan InputEvent)
	keysCh := make(chan InputEvent)
	sigCh := make(chan os.Signal, 1)
	exitCh := make(chan struct{})
	var exitOnce sync.Once
	eng.SetExitCallback(func() { exitOnce.Do(func() { close(exitCh) }) })
	eng.SetLightTapCallback(func() {
		next := frontlight.Cycle()
		display.SetLightMode(next)
	})

	stopWS := make(chan struct{})
	go func() { _ = ws.Run(stopWS) }()
	defer func() {
		close(stopWS)
		ws.Close()
	}()
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	if *touchDev == "" {
		*touchDev, _ = FindInputDevice("cyttsp5_mt")
	}
	if *keysDev == "" {
		*keysDev, _ = FindInputDevice("gpio-keys")
	}
	touch, te := os.Open(*touchDev)
	keys, ke := os.Open(*keysDev)
	if te != nil || ke != nil {
		if touch != nil {
			_ = touch.Close()
		}
		if keys != nil {
			_ = keys.Close()
		}
		fmt.Fprintln(os.Stderr, "input open failed", te, ke)
		return
	}
	grabTouch := false
	grabKeys := false
	cleanupInput := func() {
		if grabKeys {
			_ = UngrabInput(keys)
		}
		if grabTouch {
			_ = UngrabInput(touch)
		}
		_ = touch.Close()
		_ = keys.Close()
	}
	if err := GrabInput(touch); err != nil {
		cleanupInput()
		fmt.Fprintln(os.Stderr, "grab touch failed:", err)
		return
	}
	grabTouch = true
	if err := GrabInput(keys); err != nil {
		cleanupInput()
		fmt.Fprintln(os.Stderr, "grab keys failed:", err)
		return
	}
	grabKeys = true
	defer cleanupInput()

	go readInputEvents(touch, touchCh)
	go readInputEvents(keys, keysCh)
	var gestureTimer *time.Timer
	var gestureTimerCh <-chan time.Time
	syncGestureTimer := func() {
		need := eng.NeedsTimer()
		if need && gestureTimer == nil {
			gestureTimer = time.NewTimer(10 * time.Millisecond)
			gestureTimerCh = gestureTimer.C
		} else if !need && gestureTimer != nil {
			if !gestureTimer.Stop() {
				select {
				case <-gestureTimer.C:
				default:
				}
			}
			gestureTimer = nil
			gestureTimerCh = nil
		}
	}
	syncGestureTimer()
	nextMinuteDelay := func(now time.Time) time.Duration {
		next := now.Truncate(time.Minute).Add(time.Minute)
		d := time.Until(next)
		if d < 100*time.Millisecond {
			return time.Minute
		}
		return d
	}
	clockTimer := time.NewTimer(nextMinuteDelay(time.Now()))
	defer clockTimer.Stop()
	var statsTicker *time.Ticker
	if stats != nil {
		statsTicker = time.NewTicker(60 * time.Second)
		defer statsTicker.Stop()
	}
	powerTicker := time.NewTicker(5 * time.Second)
	defer powerTicker.Stop()
	var lastInputAt = time.Now()
	var lastTouchAt time.Time
	var lastActivityNotify time.Time
	connected := false
	linkLabel := ""
	disconnectedSince := time.Now()
	prevUSBOnline := bat.USBOnline
	if bat.USBKnown {
		lifecycle.USB(bat.USBOnline)
	}
	currentPowerState := PowerActive
	policy := &PowerPolicy{state: currentPowerState}
	applyPowerState := func(next PowerState) {
		if next == currentPowerState {
			return
		}
		previous := currentPowerState
		currentPowerState = next
		lifecycle.Power(previous, next, bat.Capacity, bat.ExternalPower, bat.USBOnline)
		switch next {
		case PowerActive:
			ws.SetSuspended(false)
			display.SetPowerState(PowerActive)
		case PowerWirelessIdle, PowerDisconnectedStandby:
			display.SetPowerState(next)
		case PowerLowBatterySleep:
			display.SetPowerState(PowerLowBatterySleep)
			ws.SetSuspended(true)
		}
		select {
		case sysPowerCh <- sysPowerAction{next: next, previous: previous}:
		default:
			// Replace stale queued transition with the latest state.
			select {
			case <-sysPowerCh:
			default:
			}
			sysPowerCh <- sysPowerAction{next: next, previous: previous}
		}
	}
	evaluatePower := func(now time.Time) {
		next := policy.Evaluate(now, bat, connected, linkLabel, lastInputAt, disconnectedSince)
		applyPowerState(next)
	}
	applyLinkEvent := func(event linkEvent) {
		connected = event.connected
		linkLabel = event.label
		lifecycle.Link(connected, linkLabel)
		display.LinkStatus(connected, linkLabel)
		if !connected {
			alertTracker.Reset()
			for {
				select {
				case <-telemetryCh:
				default:
					goto drainedTelemetry
				}
			}
		}
	drainedTelemetry:
		if connected {
			disconnectedSince = time.Time{}
		} else if disconnectedSince.IsZero() {
			disconnectedSince = time.Now()
		}
		evaluatePower(time.Now())
	}
	evaluatePower(time.Now())
	for {
		// Link transitions are control-plane events. Drain them before selecting
		// telemetry so a disconnect cannot be followed by a stale redraw/pulse.
		select {
		case event := <-linkCh:
			applyLinkEvent(event)
			continue
		default:
		}
		select {
		case e := <-touchCh:
			now := time.Now()
			previousInput, previousPower := lastInputAt, currentPowerState
			lastInputAt, lastTouchAt = now, now
			eng.ProcessEvent(e)
			evaluatePower(now)
			if currentPowerState == PowerActive && (now.Sub(lastActivityNotify) >= 3*time.Second || lastActivityNotify.IsZero() || previousPower == PowerWirelessIdle || elapsedAtLeast(now, previousInput, 5*time.Minute)) {
				display.NoteTouchAt(lastTouchAt, lastTouchX, hasTouchX)
				lastActivityNotify = now
			}
			syncGestureTimer()
		case e := <-keysCh:
			now := time.Now()
			previousInput, previousPower := lastInputAt, currentPowerState
			lastInputAt, lastTouchAt = now, now
			eng.ProcessKeyEvent(e)
			evaluatePower(now)
			if currentPowerState == PowerActive && (now.Sub(lastActivityNotify) >= 3*time.Second || lastActivityNotify.IsZero() || previousPower == PowerWirelessIdle || elapsedAtLeast(now, previousInput, 5*time.Minute)) {
				display.NoteActivity(lastTouchAt)
				lastActivityNotify = now
			}
			syncGestureTimer()
		case <-gestureTimerCh:
			eng.CheckTimers()
			if gestureTimer != nil && eng.NeedsTimer() {
				gestureTimer.Reset(10 * time.Millisecond)
			} else {
				gestureTimer = nil
				gestureTimerCh = nil
			}
			syncGestureTimer()
		case now := <-clockTimer.C:
			display.RefreshClock(now)
			clockTimer.Reset(nextMinuteDelay(now))
		case event := <-linkCh:
			applyLinkEvent(event)
		case telemetry := <-telemetryCh:
			select {
			case event := <-linkCh:
				applyLinkEvent(event)
				if !event.connected {
					continue
				}
			default:
			}
			if !connected {
				continue
			}
			display.SetTelemetry(telemetry)
			if !*noAlertPulse && (currentPowerState == PowerActive || currentPowerState == PowerWirelessIdle) {
				if kind := alertTracker.Observe(telemetry); kind != AlertPulseNone {
					frontlight.PulseAlert(kind)
				}
			}
		case <-powerTicker.C:
			bat = powerReader.Read()
			display.SetBattery(bat)
			if bat.USBKnown {
				lifecycle.USB(bat.USBOnline)
			}
			usbJustOnline := bat.USBOnline && !prevUSBOnline
			prevUSBOnline = bat.USBOnline
			evaluatePower(time.Now())
			if usbJustOnline {
				ws.TriggerReconnect()
			}
		case <-func() <-chan time.Time {
			if statsTicker == nil {
				return nil
			}
			return statsTicker.C
		}():
			if summary, ok := stats.SummaryIfChanged(); ok {
				lifecycle.Stats(summary)
			}
		case <-sigCh:
			stopReason = "signal"
			eng.send(Message{Type: "cancel"})
			return
		case <-exitCh:
			stopReason = "gesture"
			eng.send(Message{Type: "cancel"})
			return
		}
	}
}

type linkEvent struct {
	connected bool
	label     string
}

func enqueueLinkEvent(ch chan linkEvent, event linkEvent) {
	select {
	case ch <- event:
	default:
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- event:
		default:
		}
	}
}

func readInputEvents(f *os.File, out chan<- InputEvent) {
	for {
		e, err := ReadInputEvent(f)
		if err != nil {
			return
		}
		out <- e
	}
}
