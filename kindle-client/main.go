package main

import (
	"flag"
	"fmt"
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
	rightBtn := flag.String("right-btn", "right", "")
	tzOffset := flag.Int("tz-offset", 8, "")
	lightMode := flag.String("light", "low", "")
	lightFile := flag.String("light-file", "/mnt/us/extensions/magicpad/light_mode", "")
	debugStats := flag.Bool("debug-stats", false, "")
	flag.Parse()
	if *token == "" {
		if b, e := os.ReadFile(*tokenFile); e == nil {
			*token = strings.TrimSpace(string(b))
		}
	}
	_ = exec.Command("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "1").Run()
	defer exec.Command("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "0").Run()
	if !*noDisplay {
		_ = exec.Command("lipc-set-prop", "com.lab126.pillow", "disableEnablePillow", "disable").Run()
		_ = exec.Command("killall", "-STOP", "awesome").Run()
		defer func() {
			_ = exec.Command("killall", "-CONT", "awesome").Run()
			_ = exec.Command("lipc-set-prop", "com.lab126.pillow", "disableEnablePillow", "enable").Run()
		}()
	}

	frontlight := NewFrontlightController(ParseLightMode(*lightMode), *lightFile, !*noDisplay)
	frontlight.Start()
	defer frontlight.Restore()

	ws := NewWSClient(*host, *port, *token)
	display := NewDisplay(!*noDisplay)
	display.SetTZOffsetHours(*tzOffset)
	display.SetThreeMode(*three)
	display.SetLightMode(frontlight.Mode())
	display.Start(*rotate)
	defer display.Stop()
	var stats *StatsTracker
	if *debugStats {
		stats = NewStatsTracker(os.Stderr)
	}
	ws.SetLinkCallback(display.LinkStatus)
	ws.SetTelemetryCallback(display.SetTelemetry)
	eng := NewGestureEngine(messageSender{ws})
	eng.SetRotation(*rotate)
	eng.SetScale(*scale)
	eng.SetDoubleTapDrag(*doubleTapDrag)
	eng.SetDragLock(*dragLock)
	eng.SetThreeMode(*three)
	eng.SetPinchMode(*pinchMode)
	eng.SetRightButtonMode(*rightBtn)
	eng.SetStatsTracker(stats)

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
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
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
		statsTicker = time.NewTicker(10 * time.Second)
		defer statsTicker.Stop()
		defer stats.PrintSummary()
	}
	for {
		select {
		case e := <-touchCh:
			eng.ProcessEvent(e)
		case e := <-keysCh:
			eng.ProcessKeyEvent(e)
		case <-ticker.C:
			eng.CheckTimers()
		case now := <-clockTimer.C:
			display.RefreshClock(now)
			clockTimer.Reset(nextMinuteDelay(now))
		case <-func() <-chan time.Time {
			if statsTicker == nil {
				return nil
			}
			return statsTicker.C
		}():
			stats.PrintSummary()
		case <-sigCh:
			eng.send(Message{Type: "cancel"})
			return
		case <-exitCh:
			eng.send(Message{Type: "cancel"})
			return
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
