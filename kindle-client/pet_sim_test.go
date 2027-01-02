package main

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPetActionSpritesCompleteAndDistinct(t *testing.T) {
	actions := []PetAction{
		PetActionIdle,
		PetActionWalk,
		PetActionHop,
		PetActionPlayBall,
		PetActionStretch,
		PetActionGroom,
		PetActionHappy,
		PetActionCoding,
		PetActionSleep,
		PetActionLowBat,
		PetActionAlertWait,
		PetActionAlertFail,
	}
	seenFrame0 := make(map[string]PetAction)
	for _, action := range actions {
		for frame := 0; frame < 2; frame++ {
			rows := petActionSprites[frame][action]
			if len(rows) != petSpriteHeight {
				t.Fatalf("action=%s frame=%d rows=%d want=%d", action, frame, len(rows), petSpriteHeight)
			}
			for rIdx, row := range rows {
				if len(row) != petSpriteWidth {
					t.Fatalf("action=%s frame=%d row=%d width=%d want=%d", action, frame, rIdx, len(row), petSpriteWidth)
				}
			}
		}
		f0 := strings.Join(petActionSprites[0][action], "\n")
		f1 := strings.Join(petActionSprites[1][action], "\n")
		if f0 == f1 {
			t.Fatalf("action=%s has identical frame 0 and frame 1", action)
		}
		if prev, dup := seenFrame0[f0]; dup {
			t.Fatalf("action=%s duplicates sprite of action=%s", action, prev)
		}
		seenFrame0[f0] = action
	}
	if len(petBallSprite) != 6 {
		t.Fatalf("petBallSprite rows=%d want 6", len(petBallSprite))
	}
	for i, row := range petBallSprite {
		if len(row) != 6 {
			t.Fatalf("petBallSprite row %d width=%d want 6", i, len(row))
		}
	}
}

func TestPetStageRawRectAllRotations(t *testing.T) {
	cases := []struct {
		rot  int
		want image.Rectangle
	}{
		{0, image.Rect(0, 1280, 1264, 1608)},
		{90, image.Rect(68, 0, 394, 1680)},
		{180, image.Rect(0, 72, 1264, 400)},
		{270, image.Rect(870, 0, 1196, 1680)},
	}
	for _, tc := range cases {
		_, _, w, h := Transform(0, 0, tc.rot)
		l := computeUILayout(w, h, true, true)
		got := petStageRawRect(tc.rot, l.stageTop, l.stageBottom)
		if got != tc.want {
			t.Fatalf("rot=%d [%d,%d): got=%v want=%v", tc.rot, l.stageTop, l.stageBottom, got, tc.want)
		}
	}
}

func decodeGrayPNG(t *testing.T, path string) *image.Gray {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	out := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, _, _, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out.Pix[y*out.Stride+x] = uint8(r >> 8)
		}
	}
	return out
}

func TestFullRenderCropMatchesStripPixelForPixelAllRotations(t *testing.T) {
	now := time.Date(2027, 1, 2, 20, 30, 0, 0, time.UTC)
	waitTitle := "LONGESTTITLE12345"
	tel := &Telemetry{
		System: SystemMetrics{CPUPercent: 42, MemPercent: 88, MemUsedGB: 14.1, MemTotalGB: 16.0, SwapUsedGB: 4.5, DiskPercent: 91, DiskFreeGB: 18.2},
		T3: &T3Metrics{
			Available: true, RunningThreads: 2, WaitingThreads: 1, WaitingTitle: &waitTitle,
			Quotas:       []T3QuotaWindow{{Label: "5H", RemainingPercent: 12}, {Label: "WK", RemainingPercent: 55}},
			TodayCostUSD: 19.50,
			TopModels:    []T3ModelUsage{{Name: "NEON", TotalTokens: 80_000_000}, {Name: "GPT-6.2", TotalTokens: 20_000_000}},
		},
	}
	bat := BatteryInfo{Known: true, Capacity: 92, Charging: true, ExternalPower: true, USBOnline: true}
	for _, rot := range []int{0, 90, 180, 270} {
		_, _, w, h := Transform(0, 0, rot)
		// Place cat near right edge so bubble flips LEFT, with FacingLeft, JumpY, and yarn ball!
		snap := PetSnapshot{
			Action:      PetActionPlayBall,
			Frame:       1,
			X:           w - 260,
			JumpY:       44,
			FacingLeft:  true,
			Bubble:      "! LONGESTTITLE",
			Inverted:    true,
			BallVisible: true,
			BallX:       120,
			BallJumpY:   24,
		}
		dir := t.TempDir()
		fullPath := filepath.Join(dir, "full.png")
		stripPath := filepath.Join(dir, "strip.png")
		if err := renderUIImageWithSnapshot(fullPath, rot, true, "USB", LightLow.Label(), tel, bat, PowerActive, now, true, now.Add(-time.Hour), now, snap, true); err != nil {
			t.Fatalf("full rot=%d: %v", rot, err)
		}
		rawRect, err := renderPetStripImage(stripPath, rot, snap)
		if err != nil {
			t.Fatalf("strip rot=%d: %v", rot, err)
		}
		fullImg := decodeGrayPNG(t, fullPath)
		stripImg := decodeGrayPNG(t, stripPath)
		if stripImg.Bounds().Dx() != rawRect.Dx() || stripImg.Bounds().Dy() != rawRect.Dy() {
			t.Fatalf("rot=%d strip bounds=%v rawRect=%v", rot, stripImg.Bounds(), rawRect)
		}
		for y := 0; y < rawRect.Dy(); y++ {
			for x := 0; x < rawRect.Dx(); x++ {
				want := fullImg.GrayAt(rawRect.Min.X+x, rawRect.Min.Y+y).Y
				got := stripImg.GrayAt(x, y).Y
				if got != want {
					t.Fatalf("rot=%d mismatch at strip(%d,%d) raw(%d,%d): got=%d want=%d", rot, x, y, rawRect.Min.X+x, rawRect.Min.Y+y, got, want)
				}
			}
		}
		// Also verify maximum 3-row telemetry never enters the pet stage [stageTop, stageBottom).
		l := computeUILayout(w, h, true, true)
		noPetPath := filepath.Join(dir, "nopet.png")
		if err := renderUIImageWithSnapshot(noPetPath, rot, true, "USB", LightLow.Label(), tel, bat, PowerActive, now, false, now.Add(-time.Hour), now, PetSnapshot{}, false); err != nil {
			t.Fatalf("nopet rot=%d: %v", rot, err)
		}
		// Verify stage strip has no telemetry intrusion by checking full image above stageTop vs with empty snapshot.
		emptySnapPath := filepath.Join(dir, "empty_stage.png")
		if err := renderUIImageWithSnapshot(emptySnapPath, rot, true, "USB", LightLow.Label(), tel, bat, PowerActive, now, true, now.Add(-time.Hour), now, PetSnapshot{Action: PetActionIdle, X: 200}, true); err != nil {
			t.Fatalf("empty stage rot=%d: %v", rot, err)
		}
		emptyImg := decodeGrayPNG(t, emptySnapPath)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if y >= l.stageTop && y < l.stageBottom {
					continue
				}
				rx, ry := InverseTransform(x, y, rot)
				if fullImg.GrayAt(rx, ry).Y != emptyImg.GrayAt(rx, ry).Y {
					t.Fatalf("rot=%d pet/bubble bled outside stage [%d,%d) at logical (%d,%d)", rot, l.stageTop, l.stageBottom, x, y)
				}
			}
		}
	}
}

func TestPetStripErasesPreviousSpriteAndBall(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "s1.png")
	p2 := filepath.Join(dir, "s2.png")
	s1 := PetSnapshot{Action: PetActionPlayBall, Frame: 0, X: 100, BallVisible: true, BallX: 380, BallJumpY: 12}
	s2 := PetSnapshot{Action: PetActionIdle, Frame: 0, X: 1200, BallVisible: false}
	rect1, err := renderPetStripImage(p1, 90, s1)
	if err != nil {
		t.Fatal(err)
	}
	rect2, err := renderPetStripImage(p2, 90, s2)
	if err != nil {
		t.Fatal(err)
	}
	if rect1 != rect2 {
		t.Fatalf("raw rects differed: %v vs %v", rect1, rect2)
	}
	img1 := decodeGrayPNG(t, p1)
	img2 := decodeGrayPNG(t, p2)
	// Check logical area around old cat (x=150..250, y=1080..1150) had ink in img1 and is pure white in img2.
	hadInk := false
	for y := 1080; y < 1150; y++ {
		for x := 150; x < 250; x++ {
			rx, ry := InverseTransform(x, y, 90)
			lx, ly := rx-rect1.Min.X, ry-rect1.Min.Y
			if img1.GrayAt(lx, ly).Y < 200 {
				hadInk = true
			}
			if img2.GrayAt(lx, ly).Y != 255 {
				t.Fatalf("stale pixel left at logical (%d,%d): got=%d", x, y, img2.GrayAt(lx, ly).Y)
			}
		}
	}
	if !hadInk {
		t.Fatal("expected ink at old cat position in first strip")
	}
}

func TestPetSimulatorWalkHopBallCodingAlertWakeAndPower(t *testing.T) {
	base := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	sim := NewPetSimulator(90)
	sim.SetRandIntn(func(n int) int { return 0 })

	activeCtx := PetContext{Connected: true, LinkLabel: "USB", PowerState: PowerActive, StartedAt: base, Lively: true}
	sim.SyncContext(activeCtx, base)

	// 1. Walk wall bounce
	sim.action = PetActionWalk
	sim.x = 60
	sim.facingLeft = true
	sim.stepsRemaining = 3
	sim.lastStepAt, sim.hasStepAt = base, true
	if !sim.Advance(base.Add(600*time.Millisecond), true) {
		t.Fatal("expected walk step")
	}
	if sim.x != 48 || sim.facingLeft {
		t.Fatalf("expected left-wall bounce: x=%d facingLeft=%v", sim.x, sim.facingLeft)
	}

	// 2. Hop parabolic jump & edge clamping
	sim.action = PetActionHop
	sim.x = 1680 - 48 - sim.spriteW
	sim.facingLeft = false
	sim.frame = 0
	sim.stepsRemaining = 4
	sim.lastStepAt, sim.hasStepAt = base, true
	var jumps []int
	now := base
	for i := 0; i < 4; i++ {
		now = now.Add(600 * time.Millisecond)
		sim.Advance(now, true)
		jumps = append(jumps, sim.jumpY)
		if sim.x > 1680-48-sim.spriteW {
			t.Fatalf("hop exceeded right runway bound: x=%d", sim.x)
		}
	}
	if jumps[0] != 50 || jumps[1] != 26 || jumps[2] != 0 {
		t.Fatalf("unexpected parabolic jump sequence: %v", jumps)
	}

	// 3. PlayBall guaranteed termination & runway clamping
	sim.action = PetActionPlayBall
	sim.x = 1350
	sim.facingLeft = false
	sim.stepsRemaining = 6
	sim.ballVisible = false
	sim.lastStepAt, sim.hasStepAt = now, true
	terminated := false
	for i := 0; i < 10; i++ {
		now = now.Add(600 * time.Millisecond)
		sim.Advance(now, true)
		if sim.ballVisible {
			ballSize := petBallSizeForWidth(sim.w)
			if sim.ballX < 48 || sim.ballX > sim.w-48-ballSize {
				t.Fatalf("ball left runway bounds: ballX=%d", sim.ballX)
			}
		}
		if sim.action != PetActionPlayBall {
			terminated = true
			break
		}
	}
	if !terminated || sim.ballVisible {
		t.Fatalf("play ball did not terminate cleanly: action=%s ballVisible=%v", sim.action, sim.ballVisible)
	}

	// 4. Coding NextDelay must be ~3s (NOT 600ms spin!)
	codingCtx := activeCtx
	codingCtx.Telemetry = &Telemetry{T3: &T3Metrics{Available: true, RunningThreads: 1}}
	sim.SyncContext(codingCtx, now)
	if sim.action != PetActionCoding {
		t.Fatalf("expected coding action, got %s", sim.action)
	}
	if d := sim.NextDelay(now.Add(700*time.Millisecond), true); d < 2*time.Second || d > 3*time.Second {
		t.Fatalf("coding NextDelay should be ~2.3s, got %v", d)
	}
	if sim.Advance(now.Add(700*time.Millisecond), true) {
		t.Fatal("coding advanced too early")
	}
	if !sim.Advance(now.Add(3*time.Second), true) {
		t.Fatal("coding failed to toggle at 3s")
	}

	// 5. Alert single entry hop (no repeat hop on duplicate telemetry)
	now = now.Add(5 * time.Second)
	title := "APPROVE PR"
	alertCtx := activeCtx
	alertCtx.Telemetry = &Telemetry{T3: &T3Metrics{Available: true, WaitingThreads: 1, WaitingTitle: &title}}
	sim.SyncContext(alertCtx, now)
	if sim.action != PetActionAlertWait || sim.jumpY == 0 {
		t.Fatalf("expected alert entry hop: action=%s jumpY=%d", sim.action, sim.jumpY)
	}
	now = now.Add(500 * time.Millisecond)
	if !sim.Advance(now, true) || sim.jumpY != 0 {
		t.Fatalf("expected alert hop to land: jumpY=%d", sim.jumpY)
	}
	if d := sim.NextDelay(now, true); d != 0 {
		t.Fatalf("expected steady alert NextDelay=0, got %v", d)
	}
	// Duplicate telemetry must not re-hop.
	sim.SyncContext(alertCtx, now.Add(time.Second))
	if sim.jumpY != 0 {
		t.Fatalf("duplicate alert telemetry caused repeat hop: jumpY=%d", sim.jumpY)
	}

	// 6. Sleep -> Poke wake hop completes in 600ms (not 5-9s) and SyncContext preserves wakeBurst
	now = now.Add(10 * time.Minute)
	sleepCtx := PetContext{Connected: true, LinkLabel: "USB", PowerState: PowerActive, StartedAt: base, Lively: true}
	sim.SyncContext(sleepCtx, now)
	if sim.action != PetActionSleep || sim.NextDelay(now, true) != 0 {
		t.Fatalf("expected sleep with NextDelay=0: action=%s delay=%v", sim.action, sim.NextDelay(now, true))
	}
	if !sim.Poke(now, 200, true, true) {
		t.Fatal("expected wake poke to succeed")
	}
	awakeCtx := sleepCtx
	awakeCtx.LastTouchAt = now
	sim.SyncContext(awakeCtx, now)
	if d := sim.NextDelay(now, true); d != 600*time.Millisecond {
		t.Fatalf("expected wakeBurst NextDelay=600ms, got %v", d)
	}
	if !sim.Advance(now.Add(600*time.Millisecond), true) || sim.jumpY != 0 {
		t.Fatalf("expected wakeBurst to land after 600ms: jumpY=%d", sim.jumpY)
	}

	// 7. Poke cooldown (4s) and turn-toward-touchX preserved across SyncContext
	if sim.Poke(now.Add(2*time.Second), 100, true, true) {
		t.Fatal("expected poke within 4s cooldown to be ignored")
	}
	sim.x = 1200
	pokeAt := now.Add(5 * time.Second)
	if !sim.Poke(pokeAt, 100, true, true) {
		t.Fatal("expected poke after cooldown to succeed")
	}
	if sim.action != PetActionWalk || !sim.facingLeft {
		t.Fatalf("expected walk left toward touchX=100, got action=%s facingLeft=%v", sim.action, sim.facingLeft)
	}
	// SyncContext must NOT clobber the active Walk poke back to Happy.
	awakeCtx.LastTouchAt = pokeAt
	sim.SyncContext(awakeCtx, pokeAt)
	if sim.action != PetActionWalk {
		t.Fatalf("SyncContext clobbered active Walk poke to %s", sim.action)
	}

	// 8. Battery-saver mode (!lively) returns NextDelay=0
	if d := sim.NextDelay(pokeAt, false); d != 0 {
		t.Fatalf("expected battery-saver NextDelay=0, got %v", d)
	}
}

func TestDisplayCoalescingPriorityAndMockFBInkArgs(t *testing.T) {
	d := NewDisplay(true)
	d.started = true
	d.rotate = 90
	d.status = true
	d.linkLabel = "USB"
	d.stripCleanupEvery = 2

	// Coalescing priority: FullScreen > PetStrip and pendingTelemetry preserved.
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	d.enqueue(renderFullScreen, now, true)
	d.enqueue(renderPetStrip, now.Add(time.Second), false)
	scope, _, tel := d.dequeuePending()
	if scope != renderFullScreen || !tel {
		t.Fatalf("strip downgraded full screen: scope=%v tel=%v", scope, tel)
	}

	// SetPetEnabled must enqueue renderFullScreen (not PetStrip).
	d.SetPetEnabled(false)
	scope, _, _ = d.dequeuePending()
	if scope != renderFullScreen {
		t.Fatalf("SetPetEnabled enqueued scope=%v want renderFullScreen", scope)
	}
	d.SetPetEnabled(true)
	_, _, _ = d.dequeuePending()

	// Verify exact fbink CLI args and error counting.
	var mu sync.Mutex
	var recorded [][]string
	failNext := false
	d.runner = func(_ string, args ...string) error {
		mu.Lock()
		defer mu.Unlock()
		recorded = append(recorded, append([]string(nil), args...))
		if failNext {
			failNext = false
			return errors.New("fbink boom")
		}
		return nil
	}

	// Flashless full-screen must NOT pass -c or -f.
	d.renderSync(renderFullScreen, now, false)
	// Flashing full-screen MUST pass -c and -f.
	d.renderSync(renderFullScreenFlash, now, false)
	// Failed strip render must NOT increment stripPartialCount.
	failNext = true
	d.renderSync(renderPetStrip, now, false)
	if d.stripPartialCount != 0 {
		t.Fatalf("failed strip incremented stripPartialCount=%d", d.stripPartialCount)
	}
	// Two successful strip renders reach threshold=2 -> third auto-flashes strip and resets counter.
	d.renderSync(renderPetStrip, now, false)
	d.renderSync(renderPetStrip, now, false)
	d.renderSync(renderPetStrip, now, false)
	if d.stripPartialCount != 0 {
		t.Fatalf("cleanup flash did not reset stripPartialCount=%d", d.stripPartialCount)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(recorded) != 6 {
		t.Fatalf("expected 6 fbink calls, got %d: %v", len(recorded), recorded)
	}
	if strings.Contains(strings.Join(recorded[0], " "), "-c") || strings.Contains(strings.Join(recorded[0], " "), "-f") {
		t.Fatalf("flashless full-screen passed -c/-f: %v", recorded[0])
	}
	if !strings.Contains(strings.Join(recorded[1], " "), "-c -f") {
		t.Fatalf("flashing full-screen missing -c -f: %v", recorded[1])
	}
	if !strings.Contains(strings.Join(recorded[3], " "), "x=68,y=0") || strings.Contains(strings.Join(recorded[3], " "), "-f") {
		t.Fatalf("unexpected normal strip args: %v", recorded[3])
	}
	if !strings.Contains(strings.Join(recorded[5], " "), "-f") || !strings.Contains(strings.Join(recorded[5], " "), "x=68,y=0") {
		t.Fatalf("expected cleanup strip flash args: %v", recorded[5])
	}
}

func TestGestureEngineTouchStartCallbackSplitFramesAndRotations(t *testing.T) {
	for _, rot := range []int{0, 90, 180, 270} {
		eng := NewGestureEngine(nil)
		eng.SetRotation(rot)
		var calls [][2]int
		eng.SetTouchStartCallback(func(x, y int) {
			calls = append(calls, [2]int{x, y})
		})
		// Split evdev frames: frame 1 supplies only X (incomplete), frame 2 supplies Y.
		eng.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_SLOT, Value: 0})
		eng.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_TRACKING_ID, Value: 1})
		eng.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_POSITION_X, Value: 300})
		eng.ProcessEvent(InputEvent{Type: EV_SYN, Code: SYN_REPORT})
		if len(calls) != 0 {
			t.Fatalf("rot=%d fired before Y arrived: %v", rot, calls)
		}
		eng.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_POSITION_Y, Value: 900})
		eng.ProcessEvent(InputEvent{Type: EV_SYN, Code: SYN_REPORT})
		if len(calls) != 1 {
			t.Fatalf("rot=%d expected 1 touchStart callback after split frame, got %v", rot, calls)
		}
		wantX, wantY, _, _ := Transform(300, 900, rot)
		if calls[0][0] != wantX || calls[0][1] != wantY {
			t.Fatalf("rot=%d got (%d,%d) want (%d,%d)", rot, calls[0][0], calls[0][1], wantX, wantY)
		}
		// Subsequent move frames in the same stroke must NOT re-fire touchStart.
		eng.ProcessEvent(InputEvent{Type: EV_ABS, Code: ABS_MT_POSITION_X, Value: 320})
		eng.ProcessEvent(InputEvent{Type: EV_SYN, Code: SYN_REPORT})
		if len(calls) != 1 {
			t.Fatalf("rot=%d re-fired touchStart during active stroke: %v", rot, calls)
		}
	}
}
