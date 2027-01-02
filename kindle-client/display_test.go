package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRenderUIImage(t *testing.T) {
	for _, rot := range []int{0, 90, 180, 270} {
		path := filepath.Join(t.TempDir(), "ui.png")
		if err := RenderUIImage(path, rot, true); err != nil {
			t.Fatalf("rotate=%d: %v", rot, err)
		}
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != RawWidth || img.Bounds().Dy() != RawHeight {
			t.Fatalf("rotate=%d bounds=%v", rot, img.Bounds())
		}
	}
}

func TestRenderUIImageAtDrawsClockInCenter(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "c1.png")
	p2 := filepath.Join(dir, "c2.png")
	t1 := time.Date(2026, 12, 27, 20, 38, 0, 0, time.FixedZone("CST", 8*3600))
	t2 := time.Date(2026, 12, 27, 11, 11, 0, 0, time.FixedZone("CST", 8*3600))
	if err := RenderUIImageAt(p1, 90, true, t1); err != nil {
		t.Fatal(err)
	}
	if err := RenderUIImageAt(p2, 90, true, t2); err != nil {
		t.Fatal(err)
	}
	b1, err := os.ReadFile(p1)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := os.ReadFile(p2)
	if err != nil {
		t.Fatal(err)
	}
	if string(b1) == string(b2) {
		t.Fatalf("expected different PNG output for 20:38 vs 11:11")
	}
}

func TestRenderUIImageBatteryBadge(t *testing.T) {
	now := time.Date(2026, 12, 28, 14, 30, 0, 0, time.FixedZone("CST", 8*3600))
	plain := filepath.Join(t.TempDir(), "plain.png")
	charging := filepath.Join(t.TempDir(), "charging.png")
	low := filepath.Join(t.TempDir(), "low.png")
	if err := renderUIImageWithLinkBattery(plain, 0, true, "USB", LightLow.Label(), nil, BatteryInfo{Capacity: -1}, PowerActive, now); err != nil {
		t.Fatal(err)
	}
	if err := renderUIImageWithLinkBattery(charging, 0, true, "USB", LightLow.Label(), nil, BatteryInfo{Known: true, Capacity: 72, Charging: true}, PowerActive, now); err != nil {
		t.Fatal(err)
	}
	if err := renderUIImageWithLinkBattery(low, 0, true, "USB", LightLow.Label(), nil, BatteryInfo{Known: true, Capacity: 20}, PowerActive, now); err != nil {
		t.Fatal(err)
	}
	plainBytes, _ := os.ReadFile(plain)
	chargingBytes, _ := os.ReadFile(charging)
	lowBytes, _ := os.ReadFile(low)
	if string(plainBytes) == string(chargingBytes) || string(chargingBytes) == string(lowBytes) {
		t.Fatal("battery badge did not change rendered image")
	}
}

func TestDisplayPowerStateSuppressesTelemetryAndClock(t *testing.T) {
	d := NewDisplay(false)
	d.LinkStatus(true, "WIFI")
	tel := Telemetry{System: SystemMetrics{MemPercent: 90}}
	d.SetPowerState(PowerWirelessIdle)
	d.SetTelemetry(tel)
	if d.telemetry == nil {
		t.Fatal("telemetry should remain cached while idle")
	}
	d.SetPowerState(PowerDisconnectedStandby)
	d.RefreshClock(time.Date(2026, 12, 28, 14, 31, 0, 0, time.Local))
	d.SetPowerState(PowerLowBatterySleep)
	if d.powerState != PowerLowBatterySleep {
		t.Fatal("expected low battery state")
	}
}

func TestRenderUIImageWithTelemetryAllRotationsAndAlerts(t *testing.T) {
	waitTitle := "REVIEW PR"
	tel := &Telemetry{
		System: SystemMetrics{
			CPUPercent:  68,
			MemPercent:  89,
			MemUsedGB:   14.2,
			MemTotalGB:  16.0,
			SwapUsedGB:  6.5,
			DiskPercent: 92,
			DiskFreeGB:  15.4,
		},
		T3: &T3Metrics{
			Available:      true,
			RunningThreads: 2,
			WaitingThreads: 1,
			FailedThreads:  1,
			WaitingTitle:   &waitTitle,
			Quotas: []T3QuotaWindow{
				{Label: "5H", RemainingPercent: 12},
				{Label: "WK", RemainingPercent: 4},
				{Label: "CG-5H", RemainingPercent: 100},
			},
			TodayCostUSD: 25.25,
			TopModels: []T3ModelUsage{
				{Name: "NEON", TotalTokens: 70_900_000, CostUSD: 22.27},
				{Name: "DS-FLASH", TotalTokens: 42_900_000, CostUSD: 0.60},
				{Name: "GPT-6.1", TotalTokens: 7_100_000, CostUSD: 1.39},
			},
		},
	}
	now := time.Date(2026, 12, 28, 14, 30, 0, 0, time.FixedZone("CST", 8*3600))
	for _, rot := range []int{0, 90, 180, 270} {
		plain := filepath.Join(t.TempDir(), "plain.png")
		withTel := filepath.Join(t.TempDir(), "tel.png")
		if err := renderUIImageWithLink(plain, rot, true, "USB", LightLow.Label(), nil, now); err != nil {
			t.Fatalf("plain rotate=%d: %v", rot, err)
		}
		if err := renderUIImageWithLink(withTel, rot, true, "USB", LightLow.Label(), tel, now); err != nil {
			t.Fatalf("tel rotate=%d: %v", rot, err)
		}
		b1, _ := os.ReadFile(plain)
		b2, _ := os.ReadFile(withTel)
		if string(b1) == string(b2) {
			t.Fatalf("rotate=%d: telemetry image matched plain image", rot)
		}
	}
}

func TestDisplayTelemetryClearedOnDisconnectAndIgnoredWhileDisconnected(t *testing.T) {
	d := NewDisplay(false)
	tel := Telemetry{System: SystemMetrics{CPUPercent: 40, MemPercent: 80, MemUsedGB: 12.8, MemTotalGB: 16.0, DiskPercent: 85, DiskFreeGB: 40.0}}

	// While disconnected, telemetry must be ignored.
	d.SetTelemetry(tel)
	if d.telemetry != nil {
		t.Fatalf("expected telemetry ignored while disconnected, got %+v", d.telemetry)
	}

	// While connected, telemetry is stored.
	d.LinkStatus(true, "USB")
	d.SetTelemetry(tel)
	if d.telemetry == nil || d.telemetry.System.CPUPercent != 40 {
		t.Fatalf("expected telemetry stored while connected, got %+v", d.telemetry)
	}

	// Disconnect clears telemetry, and a late telemetry call cannot repopulate it.
	d.LinkStatus(false, "")
	if d.telemetry != nil {
		t.Fatalf("expected telemetry cleared on disconnect, got %+v", d.telemetry)
	}
	d.SetTelemetry(tel)
	if d.telemetry != nil {
		t.Fatalf("expected late telemetry after disconnect to be ignored, got %+v", d.telemetry)
	}
}

func TestDisplayNormalizesAndRestoresFBRotation(t *testing.T) {
	fbRot := filepath.Join(t.TempDir(), "rotate")
	if err := os.WriteFile(fbRot, []byte("2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := NewDisplay(true)
	d.path = filepath.Join(t.TempDir(), "nonexistent-fbink")
	d.fbRotatePath = fbRot
	d.Start(90)
	got, _ := os.ReadFile(fbRot)
	if string(got) != "0\n" {
		t.Fatalf("expected fb rotate normalized to 0, got %q", string(got))
	}
	d.Stop()
	got, _ = os.ReadFile(fbRot)
	if string(got) != "2\n" {
		t.Fatalf("expected fb rotate restored to 2, got %q", string(got))
	}
}

func TestRenderUIHeaderNoOverlapWithBatteryBadge(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 34, 0, 0, time.UTC)
	bat := BatteryInfo{Known: true, Capacity: 100, Charging: true, USBOnline: true}
	decodeGray := func(path string) [][]uint8 {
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
		out := make([][]uint8, b.Dy())
		for y := 0; y < b.Dy(); y++ {
			out[y] = make([]uint8, b.Dx())
			for x := 0; x < b.Dx(); x++ {
				r, _, _, _ := img.At(x, y).RGBA()
				out[y][x] = uint8(r >> 8)
			}
		}
		return out
	}
	for _, rot := range []int{0, 90} {
		dir := t.TempDir()
		p1 := filepath.Join(dir, "plain.png")
		p2 := filepath.Join(dir, "bat.png")
		if err := renderUIImageWithLinkBattery(p1, rot, true, "WIFI", "LIGHT:AUTO", nil, BatteryInfo{}, PowerActive, now); err != nil {
			t.Fatal(err)
		}
		if err := renderUIImageWithLinkBattery(p2, rot, true, "WIFI", "LIGHT:AUTO", nil, bat, PowerActive, now); err != nil {
			t.Fatal(err)
		}
		g1 := decodeGray(p1)
		g2 := decodeGray(p2)
		_, _, w, _ := Transform(0, 0, rot)
		pillLeft, pillRight := w/2-145, w/2+145
		for y := 16; y <= 64; y++ {
			for x := pillLeft; x <= pillRight; x++ {
				px, py := InverseTransform(x, y, rot)
				if g1[py][px] != g2[py][px] {
					t.Fatalf("rotate=%d: battery badge/status overlapped center pill at logical (%d,%d)", rot, x, y)
				}
			}
		}
	}
}

func TestDisplaySetBatterySuppressesStandbyPercentageChurn(t *testing.T) {
	d := NewDisplay(true)
	d.started = true
	d.reqCh = make(chan renderRequest, 1)
	d.powerState = PowerDisconnectedStandby
	d.battery = BatteryInfo{Known: true, Capacity: 50, Charging: false, USBOnline: false}

	// Routine 1% drop while in disconnected standby must NOT enqueue a redraw.
	d.SetBattery(BatteryInfo{Known: true, Capacity: 49, Charging: false, USBOnline: false})
	select {
	case req := <-d.reqCh:
		t.Fatalf("unexpected standby redraw on 1%% drop: %+v", req)
	default:
	}

	// Plugging in USB charger MUST enqueue a redraw so CHG badge updates.
	d.SetBattery(BatteryInfo{Known: true, Capacity: 49, Charging: true, ExternalPower: true, USBOnline: true})
	select {
	case <-d.reqCh:
	default:
		t.Fatalf("expected redraw when charging state changed")
	}

	// A full battery remains externally powered but is no longer charging;
	// this must redraw promptly from CHG to BAT.
	d.SetBattery(BatteryInfo{Known: true, Capacity: 100, Charging: false, ExternalPower: true, USBOnline: true})
	select {
	case <-d.reqCh:
	default:
		t.Fatalf("expected redraw when charging changed to full")
	}
}

func TestTelemetryAlertSignatureIncludesT3RunningAndWaitingTitle(t *testing.T) {
	title := "build queue"
	a := Telemetry{T3: &T3Metrics{Available: true, WaitingThreads: 1, RunningThreads: 0, WaitingTitle: &title}}
	b := a
	running := 2
	b.T3 = &T3Metrics{Available: true, WaitingThreads: 1, RunningThreads: running, WaitingTitle: &title}
	if telemetryAlertSignature(a) == telemetryAlertSignature(b) {
		t.Fatal("running transition did not change alert signature")
	}
	other := "deploy queue"
	c := a
	c.T3 = &T3Metrics{Available: true, WaitingThreads: 1, WaitingTitle: &other}
	if telemetryAlertSignature(a) == telemetryAlertSignature(c) {
		t.Fatal("waiting title change did not change alert signature")
	}
	unavail := Telemetry{T3: &T3Metrics{Available: false, WaitingThreads: 5, FailedThreads: 2, WaitingTitle: &other}}
	empty := Telemetry{}
	if telemetryAlertSignature(unavail) != telemetryAlertSignature(empty) {
		t.Fatal("unavailable T3 metrics should not alter alert signature")
	}
}

func TestRenderPetAcrossRotationsNoOverlap(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 34, 0, 0, time.UTC)
	title := "LONGESTTITLE12345"
	tel := &Telemetry{T3: &T3Metrics{Available: true, WaitingThreads: 2, WaitingTitle: &title}}
	decodeGray := func(path string) [][]uint8 {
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
		if b.Dx() != RawWidth || b.Dy() != RawHeight {
			t.Fatalf("unexpected bounds=%v", b)
		}
		out := make([][]uint8, b.Dy())
		for y := 0; y < b.Dy(); y++ {
			out[y] = make([]uint8, b.Dx())
			for x := 0; x < b.Dx(); x++ {
				r, _, _, _ := img.At(x, y).RGBA()
				out[y][x] = uint8(r >> 8)
			}
		}
		return out
	}
	for _, rot := range []int{0, 90, 180, 270} {
		dir := t.TempDir()
		noPet := filepath.Join(dir, "nopet.png")
		withPet := filepath.Join(dir, "pet.png")
		if err := renderUIImageWithLinkBatteryOptions(noPet, rot, true, "USB", LightLow.Label(), tel, BatteryInfo{Known: true, Capacity: 88}, PowerActive, now, false, now.Add(-time.Hour), time.Time{}); err != nil {
			t.Fatalf("nopet rotate=%d: %v", rot, err)
		}
		if err := renderUIImageWithLinkBatteryOptions(withPet, rot, true, "USB", LightLow.Label(), tel, BatteryInfo{Known: true, Capacity: 88}, PowerActive, now, true, now.Add(-time.Hour), time.Time{}); err != nil {
			t.Fatalf("pet rotate=%d: %v", rot, err)
		}
		g1 := decodeGray(noPet)
		g2 := decodeGray(withPet)
		_, _, w, h := Transform(0, 0, rot)
		footerY := h - 42
		padCenterY := (64 + footerY) / 2
		dh, telShift := 290, 80
		if w < 1400 {
			dh, telShift = 236, 60
		}
		clockY := padCenterY - dh/2 - 36 - telShift
		petPixels := 0
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				px, py := InverseTransform(x, y, rot)
				if g1[py][px] == g2[py][px] {
					continue
				}
				if y <= 64 {
					t.Fatalf("rotate=%d: pet overlapped header at logical (%d,%d)", rot, x, y)
				}
				if y >= clockY {
					t.Fatalf("rotate=%d: pet overlapped clock/lower region at logical (%d,%d) clockY=%d", rot, x, y, clockY)
				}
				if x < 36 || x >= w-36 {
					t.Fatalf("rotate=%d: pet clipped horizontal margin at logical (%d,%d) w=%d", rot, x, y, w)
				}
				petPixels++
			}
		}
		if petPixels == 0 {
			t.Fatalf("rotate=%d: expected visible pet pixels", rot)
		}
	}
}
