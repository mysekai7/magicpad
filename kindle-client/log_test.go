package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLifecycleLoggerFormatAndRedaction(t *testing.T) {
	var out bytes.Buffer
	l := NewLifecycleLoggerWriter(&out)
	l.clock = func() time.Time { return time.Date(2026, 12, 29, 6, 20, 0, 0, time.UTC) }
	l.Start(90)
	l.Start(180)
	l.USB(true)
	l.USB(true)
	l.Link(true, "USB")
	l.Power(PowerActive, PowerWirelessIdle, 85, false, false)
	l.Stats("frames=1 hz=0.0 dt_avg_ms=0.0 dt_max_ms=0.0 events=move:0,click_l:0")
	l.Stop("signal")
	got := out.String()
	for _, want := range []string{
		"2026-12-29T06:20:00Z event=start rotate=90\n",
		"2026-12-29T06:20:00Z event=usb online=1\n",
		"event=link state=up transport=USB",
		"event=power from=active to=wireless_idle bat=85 ext=0 usb=0",
		"2026-12-29T06:20:00Z event=stats frames=1 hz=0.0 dt_avg_ms=0.0 dt_max_ms=0.0 events=move:0,click_l:0\n",
		"event=stop reason=signal",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	for _, secret := range []string{"token", "192.168.15.201", "telemetry", "touch", "gesture"} {
		if strings.Contains(strings.ToLower(got), secret) {
			t.Fatalf("log leaked %q: %q", secret, got)
		}
	}
	if strings.Count(got, "event=start") != 1 || strings.Count(got, "event=usb") != 1 {
		t.Fatalf("expected deduplicated events: %q", got)
	}
}

func TestLifecycleLoggerCompactsToRecentCompleteLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "magicpad.log")
	var b strings.Builder
	for i := 0; i < 700; i++ {
		b.WriteString("2026-12-29T06:20:00Z event=usb online=1\n")
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	// Simulate start.sh holding an inherited O_APPEND descriptor on the same log file.
	extFD, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer extFD.Close()
	beforeInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	l, err := NewLifecycleLogger(path)
	if err != nil {
		t.Fatal(err)
	}
	l.Stop("test")
	if _, err := extFD.WriteString("stderr-after-compact\n"); err != nil {
		t.Fatal(err)
	}
	afterInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(beforeInfo, afterInfo) {
		t.Fatalf("compaction replaced inode; inherited stderr would be detached")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "stderr-after-compact\n") {
		t.Fatalf("external O_APPEND writer was detached after compaction")
	}
	if len(data) > lifecycleKeepSize+256 {
		t.Fatalf("compacted log too large: %d", len(data))
	}
	if len(data) > 0 && data[0] != '2' {
		t.Fatalf("compaction split a line: %q", data[:minInt(20, len(data))])
	}
	if bytes.Contains(data, []byte("\x00")) {
		t.Fatal("compacted log contains NUL")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
