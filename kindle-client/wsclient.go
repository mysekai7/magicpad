package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxWSMessageSize = 16 * 1024

type Target struct {
	Host  string
	Port  int
	Label string
}

func (t Target) Addr() string { return fmt.Sprintf("%s:%d", t.Host, t.Port) }

func ParseTargets(spec string, defaultPort int) []Target {
	if defaultPort <= 0 {
		defaultPort = 8765
	}
	var out []Target
	seen := make(map[string]bool)
	for _, raw := range strings.Split(spec, ",") {
		part := strings.TrimSpace(raw)
		if part == "" {
			continue
		}
		host := part
		port := defaultPort
		if h, pStr, err := net.SplitHostPort(part); err == nil {
			host = h
			if p, err := strconv.Atoi(pStr); err == nil && p > 0 && p <= 65535 {
				port = p
			}
		}
		key := fmt.Sprintf("%s:%d", host, port)
		if seen[key] {
			continue
		}
		seen[key] = true
		label := "WIFI"
		if strings.HasPrefix(host, "192.168.15.") {
			label = "USB"
		}
		out = append(out, Target{Host: host, Port: port, Label: label})
	}
	if len(out) == 0 {
		out = append(out, Target{Host: "192.168.15.201", Port: defaultPort, Label: "USB"})
	}
	return out
}

type SystemMetrics struct {
	CPUPercent  int     `json:"cpuPercent"`
	MemPercent  int     `json:"memPercent"`
	MemUsedGB   float64 `json:"memUsedGB"`
	MemTotalGB  float64 `json:"memTotalGB"`
	SwapUsedGB  float64 `json:"swapUsedGB"`
	DiskPercent int     `json:"diskPercent"`
	DiskFreeGB  float64 `json:"diskFreeGB"`
}

type T3QuotaWindow struct {
	Label            string `json:"label"`
	RemainingPercent int    `json:"remainingPercent"`
}

type T3ModelUsage struct {
	Name        string  `json:"name"`
	TotalTokens int64   `json:"totalTokens"`
	CostUSD     float64 `json:"costUsd"`
}

type T3Metrics struct {
	Available      bool            `json:"available"`
	RunningThreads int             `json:"runningThreads"`
	WaitingThreads int             `json:"waitingThreads"`
	FailedThreads  int             `json:"failedThreads"`
	WaitingTitle   *string         `json:"waitingTitle"`
	Quotas         []T3QuotaWindow `json:"quotas"`
	TodayCostUSD   float64         `json:"todayCostUsd"`
	TopModels      []T3ModelUsage  `json:"topModels"`
}

type Telemetry struct {
	System SystemMetrics `json:"system"`
	T3     *T3Metrics    `json:"t3"`
}

type WSClient struct {
	targets    []Target
	activeIdx  int
	token      string
	conn       net.Conn
	reader     *bufio.Reader
	mu         sync.Mutex
	closed     bool
	status     func(bool)
	linkStatus func(bool, string)
	telemetry  func(Telemetry)
	senderMu   sync.Mutex
	wakeCh     chan struct{}
	usbOnline  func() bool
	suspended  bool
}

func NewWSClient(host string, port int, token string) *WSClient {
	return &WSClient{targets: ParseTargets(host, port), token: token, wakeCh: make(chan struct{}, 1)}
}
func (c *WSClient) SetStatusCallback(f func(bool))         { c.status = f }
func (c *WSClient) SetLinkCallback(f func(bool, string))   { c.linkStatus = f }
func (c *WSClient) SetTelemetryCallback(f func(Telemetry)) { c.telemetry = f }
func (c *WSClient) SetUSBOnlineFunc(f func() bool) {
	c.mu.Lock()
	c.usbOnline = f
	if c.wakeCh == nil {
		c.wakeCh = make(chan struct{}, 1)
	}
	c.mu.Unlock()
}
func (c *WSClient) TriggerReconnect() {
	c.mu.Lock()
	if c.suspended {
		c.mu.Unlock()
		return
	}
	var dropConn net.Conn
	if c.conn != nil {
		if c.activeIdx == 0 {
			// Already connected on the primary (USB) target; keep the live link.
			c.mu.Unlock()
			return
		}
		dropConn = c.conn
		c.conn = nil
		c.reader = nil
		c.closed = true
	}
	if c.wakeCh == nil {
		c.wakeCh = make(chan struct{}, 1)
	}
	wake := c.wakeCh
	c.mu.Unlock()
	if dropConn != nil {
		_ = dropConn.Close()
	}
	select {
	case wake <- struct{}{}:
	default:
	}
}
func (c *WSClient) SetSuspended(suspended bool) {
	c.mu.Lock()
	changed := c.suspended != suspended
	c.suspended = suspended
	var dropConn net.Conn
	if suspended && c.conn != nil {
		dropConn = c.conn
		c.conn = nil
		c.reader = nil
		c.closed = true
	}
	if c.wakeCh == nil {
		c.wakeCh = make(chan struct{}, 1)
	}
	wake := c.wakeCh
	c.mu.Unlock()
	if dropConn != nil {
		_ = dropConn.Close()
	}
	if changed {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}
func (c *WSClient) isSuspended() bool { c.mu.Lock(); defer c.mu.Unlock(); return c.suspended }
func (c *WSClient) usbIsOnline() bool {
	c.mu.Lock()
	f := c.usbOnline
	c.mu.Unlock()
	return f == nil || f()
}
func (c *WSClient) ActiveTarget() Target {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.activeIdx >= 0 && c.activeIdx < len(c.targets) {
		return c.targets[c.activeIdx]
	}
	return c.targets[0]
}
func (c *WSClient) Connect() error {
	var lastErr error
	skipped := 0
	for idx, target := range c.targets {
		if target.Label == "USB" && !c.usbIsOnline() {
			skipped++
			continue
		}
		if err := c.connectTarget(idx, target); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	if skipped == len(c.targets) && len(c.targets) > 0 {
		return errors.New("usb offline")
	}
	if lastErr == nil {
		return errors.New("no websocket targets configured")
	}
	return lastErr
}
func (c *WSClient) connectTarget(idx int, target Target) error {
	conn, err := net.DialTimeout("tcp", target.Addr(), 1500*time.Millisecond)
	if err != nil {
		return err
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	keyb := make([]byte, 16)
	if _, err = rand.Read(keyb); err != nil {
		conn.Close()
		return err
	}
	key := base64.StdEncoding.EncodeToString(keyb)
	req := fmt.Sprintf("GET /ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\n\r\n", target.Addr(), key)
	if _, err = io.WriteString(conn, req); err != nil {
		conn.Close()
		return err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: "GET"})
	if err != nil {
		conn.Close()
		return err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		conn.Close()
		return fmt.Errorf("websocket upgrade status %s", resp.Status)
	}
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(h[:]) {
		conn.Close()
		return errors.New("invalid websocket accept")
	}
	c.mu.Lock()
	if c.suspended {
		c.mu.Unlock()
		_ = conn.Close()
		return errors.New("client suspended")
	}
	c.conn = conn
	c.reader = br
	c.activeIdx = idx
	c.closed = false
	c.mu.Unlock()
	if err = c.sendJSON(map[string]any{"v": 1, "type": "auth", "token": c.token}); err != nil {
		c.Close()
		return err
	}
	typ, payload, err := readWSMessage(br)
	if err != nil {
		c.Close()
		return err
	}
	if typ != 1 {
		c.Close()
		return errors.New("expected auth response")
	}
	var auth struct {
		Type   string `json:"type"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(payload, &auth); err != nil {
		c.Close()
		return err
	}
	if auth.Type == "authError" {
		c.Close()
		if auth.Reason == "" {
			auth.Reason = "authentication failed"
		}
		return errors.New(auth.Reason)
	}
	if auth.Type != "authOk" {
		c.Close()
		return fmt.Errorf("expected authOk, got %s", auth.Type)
	}
	_ = conn.SetDeadline(time.Time{})
	return nil
}
func (c *WSClient) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.conn == nil {
		c.reader = nil
		return
	}
	conn := c.conn
	// The close frame is part of the same serialized write stream as data.
	_ = writeWSFrame(conn, 8, nil)
	c.conn = nil
	c.reader = nil
	_ = conn.Close()
}
func (c *WSClient) Send(m Message) error {
	obj := map[string]any{"v": 1, "type": m.Type}
	switch m.Type {
	case "move", "dragMove":
		obj["dx"] = m.DX
		obj["dy"] = m.DY
		obj["dt"] = m.DT
	case "scrollMove":
		obj["dx"] = m.DX
		obj["dy"] = m.DY
	case "scrollStart":
		if m.Hold {
			obj["hold"] = true
		}
	case "scrollEnd":
		obj["vx"] = m.VX
		obj["vy"] = m.VY
	case "click":
		obj["button"] = m.Button
		obj["count"] = m.Count
	case "dragStart":
		if m.Button != "" {
			obj["button"] = m.Button
		}
		if m.ClickState > 0 {
			obj["clickState"] = m.ClickState
		}
	case "pinch":
		obj["direction"] = m.Direction
	case "gesture":
		obj["name"] = m.Name
	}
	return c.sendJSON(obj)
}
func (c *WSClient) sendJSON(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return io.ErrClosedPipe
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return writeWSFrame(c.conn, 1, b)
}
func writeWSFrame(w io.Writer, typ byte, payload []byte) error {
	mask := make([]byte, 4)
	if _, e := rand.Read(mask); e != nil {
		return e
	}
	n := len(payload)
	headLen := 2
	if n >= 126 && n <= 65535 {
		headLen += 2
	} else if n > 65535 {
		headLen += 8
	}
	buf := make([]byte, headLen+4+n)
	buf[0] = 0x80 | typ
	buf[1] = 0x80
	off := 2
	switch {
	case n < 126:
		buf[1] |= byte(n)
	case n <= 65535:
		buf[1] |= 126
		binary.BigEndian.PutUint16(buf[off:], uint16(n))
		off += 2
	default:
		buf[1] |= 127
		binary.BigEndian.PutUint64(buf[off:], uint64(n))
		off += 8
	}
	copy(buf[off:], mask)
	off += 4
	for i, v := range payload {
		buf[off+i] = v ^ mask[i%4]
	}
	_, err := w.Write(buf)
	return err
}

func readWSFrame(r io.Reader) (byte, []byte, error) {
	_, opcode, payload, err := readWSFrameMeta(r)
	return opcode, payload, err
}

func readWSFrameMeta(r io.Reader) (bool, byte, []byte, error) {
	var h [2]byte
	if _, e := io.ReadFull(r, h[:]); e != nil {
		return false, 0, nil, e
	}
	fin := h[0]&0x80 != 0
	opcode := h[0] & 0xf
	control := opcode >= 8
	if control && !fin {
		return false, 0, nil, errors.New("invalid fragmented control frame")
	}
	n := uint64(h[1] & 0x7f)
	if n == 126 {
		var x [2]byte
		if _, e := io.ReadFull(r, x[:]); e != nil {
			return false, 0, nil, e
		}
		n = uint64(binary.BigEndian.Uint16(x[:]))
	} else if n == 127 {
		var x [8]byte
		if _, e := io.ReadFull(r, x[:]); e != nil {
			return false, 0, nil, e
		}
		n = binary.BigEndian.Uint64(x[:])
	}
	if control && n > 125 {
		return false, 0, nil, errors.New("control frame too large")
	}
	if n > maxWSMessageSize {
		return false, 0, nil, errors.New("frame too large")
	}
	var mask [4]byte
	if h[1]&0x80 != 0 {
		if _, e := io.ReadFull(r, mask[:]); e != nil {
			return false, 0, nil, e
		}
	}
	p := make([]byte, int(n))
	if _, e := io.ReadFull(r, p); e != nil {
		return false, 0, nil, e
	}
	if h[1]&0x80 != 0 {
		for i := range p {
			p[i] ^= mask[i%4]
		}
	}
	return fin, opcode, p, nil
}

func readWSMessage(r io.Reader) (byte, []byte, error) {
	fin, opcode, payload, err := readWSFrameMeta(r)
	if err != nil {
		return 0, nil, err
	}
	if opcode >= 8 || fin {
		return opcode, payload, nil
	}
	if opcode != 1 {
		return 0, nil, errors.New("invalid fragmented message start")
	}
	message := append([]byte(nil), payload...)
	for !fin {
		fin, opcode, payload, err = readWSFrameMeta(r)
		if err != nil {
			return 0, nil, err
		}
		if opcode >= 8 {
			return 0, nil, errors.New("control frame interleaved in fragmented message")
		}
		if opcode != 0 {
			return 0, nil, errors.New("expected continuation frame")
		}
		if len(message)+len(payload) > maxWSMessageSize {
			return 0, nil, errors.New("message too large")
		}
		message = append(message, payload...)
	}
	return 1, message, nil
}
func (c *WSClient) ReadLoop() error {
	c.mu.Lock()
	reader := c.reader
	conn := c.conn
	c.mu.Unlock()
	if reader == nil || conn == nil {
		return io.ErrClosedPipe
	}
	for {
		_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
		typ, p, e := readWSMessage(reader)
		if e != nil {
			return e
		}
		switch typ {
		case 1:
			var msg struct {
				Type   string `json:"type"`
				Reason string `json:"reason"`
			}
			if json.Unmarshal(p, &msg) == nil {
				if msg.Type == "telemetry" {
					var telemetry Telemetry
					if json.Unmarshal(p, &telemetry) == nil && c.telemetry != nil {
						c.telemetry(telemetry)
					}
				}
				if msg.Type == "authError" {
					return errors.New(msg.Reason)
				}
				if msg.Type == "replaced" {
					return errors.New("replaced: " + msg.Reason)
				}
				if msg.Type == "ping" {
					_ = c.writePong(p)
				}
			}
		case 8:
			return io.EOF
		case 9:
			_ = c.writePong(p)
		}
	}
}
func (c *WSClient) writePong(p []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return io.ErrClosedPipe
	}
	return writeWSFrame(c.conn, 10, p)
}
func (c *WSClient) Heartbeat(stop <-chan struct{}) {
	t := time.NewTicker(4 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			if err := c.sendJSON(map[string]any{"v": 1, "type": "ping", "ts": float64(now.UnixNano()) / 1e9}); err != nil {
				c.Close()
				return
			}
		}
	}
}
func (c *WSClient) probePrimary(stop <-chan struct{}) {
	if len(c.targets) < 2 {
		return
	}
	primary := c.targets[0]
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			if !c.usbIsOnline() {
				continue
			}
			conn, err := net.DialTimeout("tcp", primary.Addr(), 500*time.Millisecond)
			if err == nil {
				_ = conn.Close()
				// Primary (USB) is back; drop fallback link to switch back immediately.
				c.Close()
				return
			}
		}
	}
}
func (c *WSClient) Run(stop <-chan struct{}) error {
	c.mu.Lock()
	if c.wakeCh == nil {
		c.wakeCh = make(chan struct{}, 1)
	}
	wakeCh := c.wakeCh
	c.mu.Unlock()
	backoff := 500 * time.Millisecond
	for {
		if c.isSuspended() {
			select {
			case <-stop:
				return nil
			case <-wakeCh:
				continue
			}
		}
		if err := c.Connect(); err != nil {
			timer := time.NewTimer(backoff)
			select {
			case <-stop:
				timer.Stop()
				return err
			case <-wakeCh:
				timer.Stop()
				backoff = 500 * time.Millisecond
				continue
			case <-timer.C:
				if backoff < 60*time.Second {
					backoff *= 2
					if backoff > 60*time.Second {
						backoff = 60 * time.Second
					}
				}
				continue
			}
		}
		if c.isSuspended() {
			c.Close()
			continue
		}
		backoff = 500 * time.Millisecond
		active := c.ActiveTarget()
		if c.status != nil {
			c.status(true)
		}
		if c.linkStatus != nil {
			c.linkStatus(true, active.Label)
		}
		hb := make(chan struct{})
		go c.Heartbeat(hb)
		c.mu.Lock()
		isFallback := c.activeIdx > 0
		c.mu.Unlock()
		if isFallback {
			go c.probePrimary(hb)
		}
		err := c.ReadLoop()
		close(hb)
		c.Close()
		if c.status != nil {
			c.status(false)
		}
		if c.linkStatus != nil {
			c.linkStatus(false, "")
		}
		pause := backoff
		if err != nil && len(err.Error()) >= len("replaced") && err.Error()[:len("replaced")] == "replaced" {
			pause = 5 * time.Second
		} else if isFallback {
			// Fast switch-over when reclaiming USB primary.
			pause = 150 * time.Millisecond
		}
		if c.isSuspended() {
			select {
			case <-stop:
				return err
			case <-wakeCh:
				continue
			}
		}
		timer := time.NewTimer(pause)
		select {
		case <-stop:
			timer.Stop()
			return err
		case <-wakeCh:
			timer.Stop()
			backoff = 500 * time.Millisecond
		case <-timer.C:
			if backoff < 60*time.Second {
				backoff *= 2
				if backoff > 60*time.Second {
					backoff = 60 * time.Second
				}
			}
		}
	}
}
