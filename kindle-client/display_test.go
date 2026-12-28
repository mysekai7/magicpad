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
		if err := RenderUIImage(path, rot, true, "swipe"); err != nil {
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
	if err := RenderUIImageAt(p1, 90, true, "swipe", t1); err != nil {
		t.Fatal(err)
	}
	if err := RenderUIImageAt(p2, 90, true, "swipe", t2); err != nil {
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
		if err := renderUIImageWithLink(plain, rot, true, "USB", LightLow.Label(), "swipe", nil, now); err != nil {
			t.Fatalf("plain rotate=%d: %v", rot, err)
		}
		if err := renderUIImageWithLink(withTel, rot, true, "USB", LightLow.Label(), "swipe", tel, now); err != nil {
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
