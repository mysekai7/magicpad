package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	lifecycleMaxSize  int64 = 64 * 1024
	lifecycleKeepSize int   = 32 * 1024
)

// LifecycleLogger emits a small, privacy-safe set of state transitions. It
// intentionally exposes only fixed event methods rather than arbitrary fields.
type LifecycleLogger struct {
	mu       sync.Mutex
	w        io.Writer
	file     *os.File
	path     string
	clock    func() time.Time
	started  bool
	usb      *bool
	linkKey  string
	powerKey string
	stopped  bool
}

func NewLifecycleLogger(path string) (*LifecycleLogger, error) {
	if path == "" {
		return &LifecycleLogger{w: os.Stderr, clock: time.Now}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	if err := compactLifecycleFile(path); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &LifecycleLogger{w: f, file: f, path: path, clock: time.Now}, nil
}

func NewLifecycleLoggerWriter(w io.Writer) *LifecycleLogger {
	if w == nil {
		w = io.Discard
	}
	return &LifecycleLogger{w: w, clock: time.Now}
}

func (l *LifecycleLogger) line(event string, fields ...string) {
	stamp := l.clock().UTC().Format(time.RFC3339)
	line := stamp + " event=" + event
	for _, field := range fields {
		line += " " + field
	}
	line += "\n"
	_, _ = io.WriteString(l.w, line)
	if l.file != nil {
		_ = l.file.Sync()
		_ = compactLifecycleFile(l.path)
	}
}

func (l *LifecycleLogger) Start(rotate int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.started {
		return
	}
	l.started = true
	l.line("start", fmt.Sprintf("rotate=%d", rotate))
}

func (l *LifecycleLogger) USB(online bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.usb != nil && *l.usb == online {
		return
	}
	v := online
	l.usb = &v
	l.line("usb", fmt.Sprintf("online=%d", boolInt(online)))
}

func (l *LifecycleLogger) Link(connected bool, transport string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if transport == "" && l.linkKey != "" {
		parts := strings.Split(l.linkKey, ":")
		if len(parts) == 2 {
			transport = parts[1]
		}
	}
	if transport != "USB" && transport != "WIFI" {
		transport = "UNKNOWN"
	}
	state := "down"
	if connected {
		state = "up"
	}
	key := state + ":" + transport
	if l.linkKey == key {
		return
	}
	l.linkKey = key
	l.line("link", "state="+state, "transport="+transport)
}

func (l *LifecycleLogger) Power(from, to PowerState, bat int, external, usb bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := from.String() + ":" + to.String()
	if l.powerKey == key {
		return
	}
	l.powerKey = key
	l.line("power", "from="+from.String(), "to="+to.String(), fmt.Sprintf("bat=%d", bat), fmt.Sprintf("ext=%d", boolInt(external)), fmt.Sprintf("usb=%d", boolInt(usb)))
}

func (l *LifecycleLogger) Stats(summary string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return
	}
	clean := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(summary))
	if clean == "" {
		return
	}
	l.line("stats", clean)
}

func (l *LifecycleLogger) Stop(reason string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return
	}
	l.stopped = true
	if reason == "" {
		reason = "unknown"
	}
	l.line("stop", "reason="+reason)
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func compactLifecycleFile(path string) error {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || info.Size() <= lifecycleMaxSize {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	start := len(data) - lifecycleKeepSize
	if start < 0 {
		start = 0
	}
	if start > 0 {
		if i := strings.IndexByte(string(data[start:]), '\n'); i >= 0 {
			start += i + 1
		} else {
			start = len(data)
		}
	}
	// Compact in place so existing O_APPEND descriptors (such as start.sh
	// stdout/stderr redirects) stay attached to the same inode and continue
	// writing to the visible log file instead of an unlinked inode.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data[start:]); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
