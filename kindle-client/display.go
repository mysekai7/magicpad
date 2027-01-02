package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const uiPNGPath = "/tmp/magicpad_ui.png"

// 5x7 bitmap glyphs for UI labels and date text.
var glyphs = map[rune][7]uint8{
	' ': {0, 0, 0, 0, 0, 0, 0}, '.': {0, 0, 0, 0, 0, 12, 12}, '-': {0, 0, 0, 31, 0, 0, 0},
	'<': {2, 4, 8, 16, 8, 4, 2}, '>': {8, 4, 2, 1, 2, 4, 8}, '/': {1, 2, 4, 8, 16, 0, 0},
	':': {0, 4, 0, 0, 0, 4, 0}, '(': {2, 4, 8, 8, 8, 4, 2}, ')': {8, 4, 2, 2, 2, 4, 8},
	'A': {14, 17, 17, 31, 17, 17, 17}, 'B': {30, 17, 17, 30, 17, 17, 30}, 'C': {14, 17, 16, 16, 16, 17, 14},
	'D': {30, 17, 17, 17, 17, 17, 30}, 'E': {31, 16, 16, 30, 16, 16, 31}, 'F': {31, 16, 16, 30, 16, 16, 16},
	'G': {14, 17, 16, 23, 17, 17, 15}, 'H': {17, 17, 17, 31, 17, 17, 17}, 'I': {31, 4, 4, 4, 4, 4, 31},
	'J': {7, 2, 2, 2, 2, 18, 12}, 'K': {17, 18, 20, 24, 20, 18, 17}, 'L': {16, 16, 16, 16, 16, 16, 31},
	'M': {17, 27, 21, 21, 17, 17, 17}, 'N': {17, 25, 21, 19, 17, 17, 17}, 'O': {14, 17, 17, 17, 17, 17, 14},
	'P': {30, 17, 17, 30, 16, 16, 16}, 'Q': {14, 17, 17, 17, 21, 18, 13}, 'R': {30, 17, 17, 30, 20, 18, 17},
	'S': {15, 16, 16, 14, 1, 1, 30}, 'T': {31, 4, 4, 4, 4, 4, 4}, 'U': {17, 17, 17, 17, 17, 17, 14},
	'V': {17, 17, 17, 17, 17, 10, 4}, 'W': {17, 17, 17, 21, 21, 21, 10}, 'X': {17, 17, 10, 4, 10, 17, 17},
	'Y': {17, 17, 10, 4, 4, 4, 4}, 'Z': {31, 1, 2, 4, 8, 16, 31},
	'0': {14, 17, 19, 21, 25, 17, 14}, '1': {4, 12, 4, 4, 4, 4, 14}, '2': {14, 17, 1, 2, 4, 8, 31},
	'3': {30, 1, 1, 14, 1, 1, 30}, '4': {2, 6, 10, 18, 31, 2, 2}, '5': {31, 16, 16, 30, 1, 1, 30},
	'6': {14, 16, 16, 30, 17, 17, 14}, '7': {31, 1, 2, 4, 8, 8, 8}, '8': {14, 17, 17, 14, 17, 17, 14},
	'9': {14, 17, 17, 15, 1, 1, 14},
	'%': {25, 25, 2, 4, 8, 19, 19}, '[': {14, 8, 8, 8, 8, 8, 14}, ']': {14, 2, 2, 2, 2, 2, 14}, '$': {4, 15, 20, 14, 5, 30, 4}, '+': {0, 4, 4, 31, 4, 4, 0}, '_': {0, 0, 0, 0, 0, 0, 31}, ',': {0, 0, 0, 0, 0, 12, 8}, '|': {4, 4, 4, 4, 4, 4, 4}, '!': {4, 4, 4, 4, 4, 0, 4}, '?': {14, 17, 1, 2, 4, 0, 4}, '~': {0, 0, 13, 18, 0, 0, 0}, '·': {0, 0, 12, 12, 0, 0, 0},
}

// Segment bitmasks: bit0=top(a), bit1=topRight(b), bit2=botRight(c),
// bit3=bot(d), bit4=botLeft(e), bit5=topLeft(f), bit6=mid(g).
var clockSegments = [10]uint8{
	0b0111111, // 0
	0b0000110, // 1
	0b1011011, // 2
	0b1001111, // 3
	0b1100110, // 4
	0b1101101, // 5
	0b1111101, // 6
	0b0000111, // 7
	0b1111111, // 8
	0b1101111, // 9
}

type renderRequest struct {
	full      bool
	now       time.Time
	telemetry bool
}

type Display struct {
	enabled                bool
	mu                     sync.Mutex
	path                   string
	fbRotatePath           string
	savedFBRotate          string
	rotate                 int
	status                 bool
	linkLabel              string
	lightLabel             string
	loc                    *time.Location
	reqCh                  chan renderRequest
	stopCh                 chan struct{}
	doneCh                 chan struct{}
	started                bool
	stopped                bool
	telemetry              *Telemetry
	powerState             PowerState
	battery                BatteryInfo
	lastTelemetryRender    time.Time
	lastAlertSignature     string
	lastBatteryRender      time.Time
	lastRenderedBatteryCap int
	lastRenderedBatteryOK  bool
	petEnabled             bool
	startedAt              time.Time
	lastTouchAt            time.Time
	lastRenderedPetMood    PetMood
	lastRenderedPetBubble  string
}

func NewDisplay(enabled bool) *Display {
	return &Display{
		enabled:      enabled,
		path:         "/mnt/us/usbnet/bin/fbink",
		fbRotatePath: "/sys/class/graphics/fb0/rotate",
		lightLabel:   LightLow.Label(),
		loc:          time.FixedZone("LOCAL", 8*3600),
		petEnabled:   true,
	}
}

func (d *Display) SetPetEnabled(enabled bool) {
	d.mu.Lock()
	d.petEnabled = enabled
	started := d.started
	d.mu.Unlock()
	if started {
		d.enqueue(renderRequest{full: false, now: time.Now()})
	}
}

func (d *Display) NoteActivity(now time.Time) {
	d.mu.Lock()
	d.lastTouchAt = now
	wake := d.started && d.petEnabled && d.powerState == PowerActive && d.lastRenderedPetMood == PetMoodSleep
	d.mu.Unlock()
	if wake {
		d.enqueue(renderRequest{full: false, now: now})
	}
}

func (d *Display) SetTZOffsetHours(hours int) {
	d.mu.Lock()
	d.loc = time.FixedZone("LOCAL", hours*3600)
	d.mu.Unlock()
}

func (d *Display) Location() *time.Location {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.loc == nil {
		return time.Local
	}
	return d.loc
}

func (d *Display) run(args ...string) {
	if !d.enabled {
		return
	}
	if _, e := os.Stat(d.path); e != nil {
		return
	}
	_ = exec.Command(d.path, args...).Run()
}

func setPixel(img *image.Gray, x, y int, c uint8) {
	if x >= 0 && y >= 0 && x < img.Bounds().Dx() && y < img.Bounds().Dy() {
		img.SetGray(x, y, color.Gray{Y: c})
	}
}

func drawOrientedPixel(img *image.Gray, x, y, rotate int, c uint8) {
	rx, ry := InverseTransform(x, y, rotate)
	setPixel(img, rx, ry, c)
}

func drawLine(img *image.Gray, x0, y0, x1, y1, rotate int, c uint8) {
	if x0 == x1 {
		for y := y0; y <= y1; y++ {
			drawOrientedPixel(img, x0, y, rotate, c)
		}
		return
	}
	if y0 == y1 {
		for x := x0; x <= x1; x++ {
			drawOrientedPixel(img, x, y0, rotate, c)
		}
	}
}

func fillRoundedRect(img *image.Gray, x, y, w, h, r, rotate int, c uint8) {
	if w <= 0 || h <= 0 {
		return
	}
	if r < 0 {
		r = 0
	}
	if r*2 > w {
		r = w / 2
	}
	if r*2 > h {
		r = h / 2
	}
	r2 := r * r
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			cx, cy := 0, 0
			inCorner := false
			if dx < r && dy < r {
				cx, cy, inCorner = r-1-dx, r-1-dy, true
			} else if dx >= w-r && dy < r {
				cx, cy, inCorner = dx-(w-r), r-1-dy, true
			} else if dx < r && dy >= h-r {
				cx, cy, inCorner = r-1-dx, dy-(h-r), true
			} else if dx >= w-r && dy >= h-r {
				cx, cy, inCorner = dx-(w-r), dy-(h-r), true
			}
			if inCorner && cx*cx+cy*cy > r2 {
				continue
			}
			drawOrientedPixel(img, x+dx, y+dy, rotate, c)
		}
	}
}

func drawClockDigit(img *image.Gray, digit, x, y, w, h, stroke, rotate int, c uint8) {
	if digit < 0 || digit > 9 {
		return
	}
	mask := clockSegments[digit]
	r := stroke / 2
	midY := y + h/2
	upperH := midY + stroke/2 - y
	lowerY := midY - stroke/2
	lowerH := y + h - lowerY

	if mask&(1<<0) != 0 { // top
		fillRoundedRect(img, x, y, w, stroke, r, rotate, c)
	}
	if mask&(1<<1) != 0 { // top-right
		fillRoundedRect(img, x+w-stroke, y, stroke, upperH, r, rotate, c)
	}
	if mask&(1<<2) != 0 { // bottom-right
		fillRoundedRect(img, x+w-stroke, lowerY, stroke, lowerH, r, rotate, c)
	}
	if mask&(1<<3) != 0 { // bottom
		fillRoundedRect(img, x, y+h-stroke, w, stroke, r, rotate, c)
	}
	if mask&(1<<4) != 0 { // bottom-left
		fillRoundedRect(img, x, lowerY, stroke, lowerH, r, rotate, c)
	}
	if mask&(1<<5) != 0 { // top-left
		fillRoundedRect(img, x, y, stroke, upperH, r, rotate, c)
	}
	if mask&(1<<6) != 0 { // middle
		fillRoundedRect(img, x, lowerY, w, stroke, r, rotate, c)
	}
}

func drawClockColon(img *image.Gray, cx, y, h, stroke, rotate int, c uint8) {
	r := stroke / 2
	dot1Y := y + h/3 - stroke/2
	dot2Y := y + 2*h/3 - stroke/2
	fillRoundedRect(img, cx-stroke/2, dot1Y, stroke, stroke, r, rotate, c)
	fillRoundedRect(img, cx-stroke/2, dot2Y, stroke, stroke, r, rotate, c)
}

func drawText(img *image.Gray, text string, x, y, scale, rotate int, c uint8) int {
	if scale < 1 {
		scale = 1
	}
	start := x
	for _, r := range strings.ToUpper(text) {
		if r == '\n' {
			y += 8 * scale
			x = start
			continue
		}
		g := glyphs[r]
		for gy, row := range g {
			for gx := 0; gx < 5; gx++ {
				if row&(1<<uint(4-gx)) == 0 {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						drawOrientedPixel(img, x+gx*scale+sx, y+gy*scale+sy, rotate, c)
					}
				}
			}
		}
		x += 6 * scale
	}
	return x
}

func drawCentered(img *image.Gray, text string, boxX, boxW, y, scale, rotate int, c uint8) {
	width := len([]rune(text)) * 6 * scale
	drawText(img, text, boxX+(boxW-width)/2, y, scale, rotate, c)
}

func drawPet(img *image.Gray, pet PetState, width, clockY, rotate int) {
	scale, textScale, tailScale, gap, bubbleGap := 7, 3, 3, 36, 22
	padX, padY := 12, 10
	if width >= 1400 {
		scale, textScale, tailScale, gap, bubbleGap = 9, 4, 4, 38, 28
		padX, padY = 16, 12
	}
	spriteW, spriteH := petSpriteWidth*scale, petSpriteHeight*scale
	bubbleW, bubbleH := 0, 0
	if pet.Bubble != "" {
		runes := len([]rune(pet.Bubble))
		textW := runes*6*textScale - textScale
		if textW < 0 {
			textW = 0
		}
		bubbleW = textW + padX*2
		bubbleH = 7*textScale + padY*2
	}
	blockW := spriteW
	if bubbleW > 0 {
		blockW += bubbleGap + bubbleW
	}
	top := clockY - maxInt(spriteH, bubbleH) - gap
	if top <= 64 {
		top = 65
	}
	left := (width - blockW) / 2
	if left < 36 {
		left = 36
	}
	sprite := petSprites[pet.Frame%2][pet.Mood]
	if len(sprite) == 0 {
		sprite = petSprites[pet.Frame%2][PetMoodIdle]
	}
	for sy, row := range sprite {
		for sx, ch := range row {
			if sx >= petSpriteWidth {
				break
			}
			var c uint8
			switch ch {
			case '#':
				c = 24
			case '+':
				c = 115
			case '-':
				c = 185
			default:
				continue
			}
			for dy := 0; dy < scale; dy++ {
				for dx := 0; dx < scale; dx++ {
					drawOrientedPixel(img, left+sx*scale+dx, top+sy*scale+dy, rotate, c)
				}
			}
		}
	}
	if bubbleW == 0 {
		return
	}
	bx := left + spriteW + bubbleGap
	by := top + (spriteH-bubbleH)/2
	if by <= 64 {
		by = 65
	}
	textColor := uint8(45)
	tailColor := uint8(130)
	if pet.Inverted {
		textColor = 245
		tailColor = 30
		fillRoundedRect(img, bx, by, bubbleW, bubbleH, 10, rotate, 30)
	} else {
		fillRoundedRect(img, bx, by, bubbleW, bubbleH, 10, rotate, 130)
		fillRoundedRect(img, bx+3, by+3, bubbleW-6, bubbleH-6, 7, rotate, 250)
	}
	// Clean scaled pixel pointer triangle facing the cat.
	tailMidY := by + bubbleH/2
	tailSteps := 3
	for step := 0; step < tailSteps; step++ {
		tx := bx - (step+1)*tailScale
		halfH := (tailSteps - 1 - step) * tailScale
		for y := tailMidY - halfH; y < tailMidY+halfH+tailScale; y++ {
			for dx := 0; dx < tailScale; dx++ {
				drawOrientedPixel(img, tx+dx, y, rotate, tailColor)
			}
		}
	}
	textW := len([]rune(pet.Bubble))*6*textScale - textScale
	drawText(img, pet.Bubble, bx+(bubbleW-textW)/2, by+padY, textScale, rotate, textColor)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// RenderUIImage renders using the current time (kept for compatibility).
func RenderUIImage(path string, rotate int, connected bool) error {
	return RenderUIImageAt(path, rotate, connected, time.Now())
}

// RenderUIImageAt renders a raw 1264x1680 grayscale PNG with a centered
// minimalist desk clock, telemetry rows, and top frontlight pill.
func RenderUIImageAt(path string, rotate int, connected bool, now time.Time) error {
	return renderUIImageWithLink(path, rotate, connected, "", LightLow.Label(), nil, now)
}

func renderUIImageWithLink(path string, rotate int, connected bool, linkLabel string, lightLabel string, telemetry *Telemetry, now time.Time) error {
	return renderUIImageWithLinkBattery(path, rotate, connected, linkLabel, lightLabel, telemetry, BatteryInfo{Capacity: -1}, PowerActive, now)
}

func renderUIImageWithLinkBattery(path string, rotate int, connected bool, linkLabel string, lightLabel string, telemetry *Telemetry, battery BatteryInfo, powerState PowerState, now time.Time) error {
	return renderUIImageWithLinkBatteryOptions(path, rotate, connected, linkLabel, lightLabel, telemetry, battery, powerState, now, true, now, time.Time{})
}

func renderUIImageWithLinkBatteryOptions(path string, rotate int, connected bool, linkLabel string, lightLabel string, telemetry *Telemetry, battery BatteryInfo, powerState PowerState, now time.Time, petEnabled bool, startedAt, lastTouchAt time.Time) error {
	img := image.NewGray(image.Rect(0, 0, RawWidth, RawHeight))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	_, _, w, h := Transform(0, 0, rotate)

	// Subtle outer border
	for x := 0; x < w; x++ {
		drawOrientedPixel(img, x, 0, rotate, 190)
		drawOrientedPixel(img, x, h-1, rotate, 190)
	}
	for y := 0; y < h; y++ {
		drawOrientedPixel(img, 0, y, rotate, 190)
		drawOrientedPixel(img, w-1, y, rotate, 190)
	}

	// Minimal top header
	status := "RECONNECTING"
	statusColor := uint8(140)
	if powerState == PowerDisconnectedStandby {
		status = "STANDBY"
		statusColor = 100
	} else if connected {
		if linkLabel != "" {
			status = linkLabel + " CONNECTED"
		} else {
			status = "CONNECTED"
		}
		statusColor = 80
	}
	drawText(img, "MAGICPAD", 36, 28, 3, rotate, 120)
	if lightLabel != "" {
		pillX, pillY, pillW, pillH := w/2-145, 16, 290, 48
		drawLine(img, pillX, pillY, pillX+pillW, pillY, rotate, 150)
		drawLine(img, pillX, pillY+pillH, pillX+pillW, pillY+pillH, rotate, 150)
		drawLine(img, pillX, pillY, pillX, pillY+pillH, rotate, 150)
		drawLine(img, pillX+pillW, pillY, pillX+pillW, pillY+pillH, rotate, 150)
		drawCentered(img, lightLabel, pillX, pillW, pillY+14, 3, rotate, 60)
	}
	right := status
	if battery.Known && battery.Capacity >= 0 {
		prefix := "BAT"
		if battery.Charging {
			prefix = "CHG"
		}
		badge := fmt.Sprintf("%s %d%%", prefix, battery.Capacity)
		badgeW := len([]rune(badge)) * 18
		badgeX := w - 36 - badgeW
		rightW := len([]rune(right)) * 18
		rightX := badgeX - 24 - rightW
		if battery.Capacity <= 20 {
			fillRoundedRect(img, badgeX-8, 20, badgeW+12, 42, 5, rotate, 35)
			drawText(img, badge, badgeX, 28, 3, rotate, 245)
		} else {
			drawText(img, badge, badgeX, 28, 3, rotate, 80)
		}
		drawText(img, right, rightX, 28, 3, rotate, statusColor)
	} else {
		drawText(img, right, w-36-len([]rune(right))*18, 28, 3, rotate, statusColor)
	}

	// Huge centered minimalist desk clock
	footerY := h - 42
	padCenterY := (64 + footerY) / 2

	dw, dh, stroke, gap, colonW := 165, 290, 28, 42, 74
	if w < 1400 {
		dw, dh, stroke, gap, colonW = 132, 236, 24, 32, 60
	}
	totalClockW := 4*dw + 2*gap + colonW + 2*26
	clockX := (w - totalClockW) / 2
	clockY := padCenterY - dh/2 - 36
	if telemetry != nil {
		if w >= 1400 {
			clockY -= 80
		} else {
			clockY -= 60
		}
	}
	if petEnabled {
		pet := DerivePetState(connected, powerState, telemetry, battery, now, startedAt, lastTouchAt)
		drawPet(img, pet, w, clockY, rotate)
	}

	hour := now.Hour()
	minute := now.Minute()
	d0, d1 := hour/10, hour%10
	d2, d3 := minute/10, minute%10

	x := clockX
	drawClockDigit(img, d0, x, clockY, dw, dh, stroke, rotate, 18)
	x += dw + gap
	drawClockDigit(img, d1, x, clockY, dw, dh, stroke, rotate, 18)
	x += dw + 26
	drawClockColon(img, x+colonW/2, clockY, dh, stroke, rotate, 45)
	x += colonW + 26
	drawClockDigit(img, d2, x, clockY, dw, dh, stroke, rotate, 18)
	x += dw + gap
	drawClockDigit(img, d3, x, clockY, dw, dh, stroke, rotate, 18)

	// Clean date + weekday line underneath clock
	weekdays := [...]string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}
	dateStr := fmt.Sprintf("%04d-%02d-%02d   %s", now.Year(), int(now.Month()), now.Day(), weekdays[int(now.Weekday())])
	dateY := clockY + dh + 54
	drawCentered(img, dateStr, 0, w, dateY, 4, rotate, 90)

	if telemetry != nil {
		scale := 2
		rowPitch := 40
		if w >= 1400 {
			scale = 3
			rowPitch = 52
		}
		telemetryY := dateY + 62
		rows := telemetryRows(*telemetry, w)
		for i, row := range rows {
			y := telemetryY + i*rowPitch
			if y+7*scale+12 >= footerY-14 {
				break
			}
			drawTelemetryRow(img, row, w, y, scale, rotate)
		}
	}

	// Quiet bottom gesture legend
	drawCentered(img, "2F: SCROLL / DRAG WINDOW   GRAB: APPS   KEYS: L(DRAG)/R   HOLD BOTH: EXIT", 0, w, footerY, 2, rotate, 150)

	tmpPath := path + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, path)
}

type telemetrySegment struct {
	text     string
	inverted bool
}

func telemetryRows(t Telemetry, width int) [][]telemetrySegment {
	rows := [][]telemetrySegment{{{fmt.Sprintf("CPU %d%%", t.System.CPUPercent), false}, {fmt.Sprintf("MEM %d%% %.1f/%.1fG", t.System.MemPercent, t.System.MemUsedGB, t.System.MemTotalGB), t.System.MemPercent >= 85}}}
	if t.System.SwapUsedGB >= 1 {
		rows[0] = append(rows[0], telemetrySegment{fmt.Sprintf("SWP %.1fG", t.System.SwapUsedGB), t.System.SwapUsedGB >= 4.0})
	}
	rows[0] = append(rows[0], telemetrySegment{fmt.Sprintf("DISK %d%% %.1fG FREE", t.System.DiskPercent, t.System.DiskFreeGB), t.System.DiskFreeGB < 20 || t.System.DiskPercent >= 90})
	if t.T3 != nil && t.T3.Available {
		row := []telemetrySegment{}
		if t.T3.RunningThreads > 0 {
			row = append(row, telemetrySegment{fmt.Sprintf("T3 %d RUN", t.T3.RunningThreads), false})
		}
		if t.T3.WaitingThreads > 0 {
			row = append(row, telemetrySegment{fmt.Sprintf("%d WAIT", t.T3.WaitingThreads), true})
		}
		if t.T3.FailedThreads > 0 {
			row = append(row, telemetrySegment{fmt.Sprintf("%d FAIL", t.T3.FailedThreads), true})
		}
		for _, quota := range t.T3.Quotas {
			row = append(row, telemetrySegment{fmt.Sprintf("%s:%d%%", quota.Label, quota.RemainingPercent), quota.RemainingPercent <= 15})
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
	}
	if t.T3 != nil && len(t.T3.TopModels) > 0 {
		row := []telemetrySegment{{fmt.Sprintf("TODAY $%.2f", t.T3.TodayCostUSD), false}}
		for _, model := range t.T3.TopModels {
			row = append(row, telemetrySegment{fmt.Sprintf("%s %s", model.Name, formatTokens(model.TotalTokens)), false})
		}
		rows = append(rows, row)
	}
	return rows
}

func formatTokens(tokens int64) string {
	if tokens >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(tokens)/1_000_000)
	}
	return fmt.Sprintf("%.0fK", float64(tokens)/1_000)
}

func drawTelemetryRow(img *image.Gray, row []telemetrySegment, width, y, scale, rotate int) {
	padX := 6 * scale / 2
	if padX < 6 {
		padX = 6
	}
	gap := 14 * scale / 2
	maxWidth := width - 72
	// Measure which segments fit so the rendered subset is truly centered.
	fitted := make([]telemetrySegment, 0, len(row))
	fittedWidths := make([]int, 0, len(row))
	totalW := 0
	for _, segment := range row {
		segW := len([]rune(segment.text))*6*scale + padX*2
		nextW := segW
		if len(fitted) > 0 {
			nextW += gap
		}
		if totalW+nextW > maxWidth && len(fitted) > 0 {
			break
		}
		fitted = append(fitted, segment)
		fittedWidths = append(fittedWidths, segW)
		totalW += nextW
	}
	x := (width - totalW) / 2
	pillH := 7*scale + 12
	for i, segment := range fitted {
		segW := fittedWidths[i]
		if segment.inverted {
			fillRoundedRect(img, x, y-6, segW, pillH, 6, rotate, 30)
		}
		drawText(img, segment.text, x+padX, y, scale, rotate, segment.invertedColor())
		x += segW + gap
	}
}

func (s telemetrySegment) invertedColor() uint8 {
	if s.inverted {
		return 245
	}
	return 45
}

func (d *Display) renderSync(full bool, now time.Time, telemetryRender bool) {
	if !d.enabled {
		return
	}
	d.mu.Lock()
	rotate, status, linkLabel, lightLabel, loc, telemetry := d.rotate, d.status, d.linkLabel, d.lightLabel, d.loc, d.telemetry
	battery, powerState := d.battery, d.powerState
	petEnabled, startedAt, lastTouchAt := d.petEnabled, d.startedAt, d.lastTouchAt
	d.mu.Unlock()
	if loc == nil {
		loc = time.Local
	}
	if powerState == PowerLowBatterySleep {
		return
	}
	localNow := now.In(loc)
	if err := renderUIImageWithLinkBatteryOptions(uiPNGPath, rotate, status, linkLabel, lightLabel, telemetry, battery, powerState, localNow, petEnabled, startedAt, lastTouchAt); err != nil {
		return
	}
	args := []string{"-q"}
	if full {
		args = append(args, "-c", "-f")
	}
	args = append(args, "-g", "file="+uiPNGPath)
	d.run(args...)
	d.mu.Lock()
	if petEnabled {
		pet := DerivePetState(status, powerState, telemetry, battery, localNow, startedAt, lastTouchAt)
		d.lastRenderedPetMood = pet.Mood
		d.lastRenderedPetBubble = pet.Bubble
	}
	if telemetry != nil && telemetryRender {
		d.lastTelemetryRender = now
		d.lastAlertSignature = telemetryAlertSignature(*telemetry)
	}
	if battery.Known && battery.Capacity >= 0 {
		d.lastBatteryRender = now
		d.lastRenderedBatteryCap = battery.Capacity
		d.lastRenderedBatteryOK = true
	}
	d.mu.Unlock()
}

func (d *Display) enqueue(req renderRequest) {
	if !d.enabled {
		return
	}
	d.mu.Lock()
	if !d.started || d.stopped {
		d.mu.Unlock()
		return
	}
	ch := d.reqCh
	d.mu.Unlock()
	select {
	case ch <- req:
	default:
		select {
		case <-ch:
		default:
		}
		select {
		case ch <- req:
		default:
		}
	}
}

func (d *Display) normalizeFBRotation() {
	if !d.enabled || d.fbRotatePath == "" {
		return
	}
	b, err := os.ReadFile(d.fbRotatePath)
	if err != nil {
		return
	}
	cur := strings.TrimSpace(string(b))
	if cur != "" && cur != "0" {
		d.savedFBRotate = cur
		_ = os.WriteFile(d.fbRotatePath, []byte("0\n"), 0o644)
	}
}

func (d *Display) restoreFBRotation() {
	if !d.enabled || d.fbRotatePath == "" || d.savedFBRotate == "" {
		return
	}
	_ = os.WriteFile(d.fbRotatePath, []byte(d.savedFBRotate+"\n"), 0o644)
	d.savedFBRotate = ""
}

func (d *Display) Start(rotate int) {
	d.mu.Lock()
	d.rotate = rotate
	d.status = false
	d.stopped = false
	d.startedAt = time.Now()
	d.normalizeFBRotation()
	if d.enabled && !d.started {
		d.reqCh = make(chan renderRequest, 1)
		d.stopCh = make(chan struct{})
		d.doneCh = make(chan struct{})
		d.started = true
		go d.worker()
	}
	d.mu.Unlock()
	d.renderSync(true, time.Now(), false)
}

func (d *Display) worker() {
	defer close(d.doneCh)
	for {
		select {
		case <-d.stopCh:
			return
		case req := <-d.reqCh:
			d.renderSync(req.full, req.now, req.telemetry)
		}
	}
}

// SetThreeMode is retained as a no-op for compatibility with existing scripts.
func (d *Display) SetThreeMode(_ string) {}

func (d *Display) SetLightMode(mode LightMode) {
	label := mode.Label()
	d.mu.Lock()
	changed := d.lightLabel != label
	d.lightLabel = label
	started := d.started
	d.mu.Unlock()
	if changed && started {
		d.enqueue(renderRequest{full: false, now: time.Now()})
	}
}

func (d *Display) Status(connected bool) {
	d.LinkStatus(connected, "")
}

func (d *Display) LinkStatus(connected bool, label string) {
	d.mu.Lock()
	wasConnected := d.status
	telemetryCleared := !connected && d.telemetry != nil
	if !connected {
		d.telemetry = nil
	}
	if d.status == connected && d.linkLabel == label && !telemetryCleared {
		d.mu.Unlock()
		return
	}
	d.status = connected
	d.linkLabel = label
	if (!wasConnected && connected) || telemetryCleared {
		d.lastTelemetryRender = time.Time{}
		d.lastAlertSignature = ""
	}
	d.mu.Unlock()
	d.enqueue(renderRequest{full: false, now: time.Now()})
}

func (d *Display) SetTelemetry(t Telemetry) {
	d.mu.Lock()
	if !d.status {
		d.mu.Unlock()
		return
	}
	changed := d.telemetry == nil || !telemetryEqual(*d.telemetry, t)
	alertChanged := d.lastTelemetryRender.IsZero() || telemetryAlertSignature(t) != d.lastAlertSignature
	lastRender := d.lastTelemetryRender
	tCopy := t
	d.telemetry = &tCopy
	started := d.started
	state := d.powerState
	connectedByUSB := d.linkLabel == "USB"
	charging := d.battery.Charging || d.battery.USBOnline
	d.mu.Unlock()
	if state != PowerActive {
		return
	}
	minInterval := time.Minute
	if connectedByUSB || charging {
		minInterval = 30 * time.Second
	}
	if changed && started && (alertChanged || lastRender.IsZero() || time.Since(lastRender) >= minInterval) {
		d.enqueue(renderRequest{full: false, now: time.Now(), telemetry: true})
	}
}

func telemetryAlertSignature(t Telemetry) string {
	var waiting, failed, running int
	var runningActive bool
	var waitingTitle string
	var quotas []string
	if t.T3 != nil && t.T3.Available {
		waiting, failed, running = t.T3.WaitingThreads, t.T3.FailedThreads, t.T3.RunningThreads
		runningActive = running > 0
		if t.T3.WaitingTitle != nil {
			waitingTitle = sanitizePetTitle(*t.T3.WaitingTitle, 12)
		}
		for _, q := range t.T3.Quotas {
			quotas = append(quotas, fmt.Sprintf("%s:%t", q.Label, q.RemainingPercent <= 15))
		}
	}
	return fmt.Sprintf("%t:%t:%t:%d:%t:%d:%d:%s:%s", t.System.MemPercent >= 85, t.System.SwapUsedGB >= 4, t.System.DiskPercent >= 90 || t.System.DiskFreeGB < 20, waiting, runningActive, running, failed, waitingTitle, strings.Join(quotas, ","))
}

func telemetryEqual(a, b Telemetry) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return string(ab) == string(bb)
}

func (d *Display) RefreshClock(now time.Time) {
	local := now.In(d.Location())
	d.mu.Lock()
	state := d.powerState
	d.mu.Unlock()
	if state == PowerDisconnectedStandby || state == PowerLowBatterySleep {
		return
	}
	if state == PowerWirelessIdle && local.Minute()%5 != 0 {
		return
	}
	// Gentle flashless refresh; wireless idle only reaches this path every five minutes.
	d.enqueue(renderRequest{full: state == PowerActive && local.Minute() == 0, now: now})
}

func (d *Display) SetPowerState(state PowerState) {
	d.mu.Lock()
	previous := d.powerState
	d.powerState = state
	started := d.started
	d.mu.Unlock()
	if !started || previous == state || state == PowerLowBatterySleep {
		return
	}
	if state == PowerDisconnectedStandby || previous == PowerDisconnectedStandby || previous == PowerLowBatterySleep {
		d.enqueue(renderRequest{full: previous == PowerDisconnectedStandby || previous == PowerLowBatterySleep, now: time.Now()})
	}
}

func (d *Display) SetBattery(bat BatteryInfo) {
	d.mu.Lock()
	previous := d.battery
	d.battery = bat
	firstKnown := !previous.Known && bat.Known
	capacityChanged := previous.Known && bat.Known && previous.Capacity != bat.Capacity
	chargingChanged := previous.Known && bat.Known && (previous.Charging != bat.Charging || previous.ExternalPower != bat.ExternalPower)
	lowAlertChanged := previous.Known && bat.Known && (previous.Capacity <= 20) != (bat.Capacity <= 20)
	due := d.lastBatteryRender.IsZero() || time.Since(d.lastBatteryRender) >= time.Minute
	started := d.started
	state := d.powerState
	d.mu.Unlock()
	if !started || state == PowerLowBatterySleep {
		return
	}
	shouldRender := chargingChanged || lowAlertChanged
	if state == PowerActive {
		shouldRender = shouldRender || firstKnown || (capacityChanged && due)
	}
	if shouldRender {
		d.enqueue(renderRequest{full: false, now: time.Now()})
	}
}

func (d *Display) Stop() {
	d.mu.Lock()
	wasStarted := d.started && !d.stopped
	d.stopped = true
	stopCh := d.stopCh
	doneCh := d.doneCh
	d.mu.Unlock()
	if wasStarted {
		close(stopCh)
		<-doneCh
	}
	d.mu.Lock()
	d.restoreFBRotation()
	d.mu.Unlock()
	if d.enabled {
		d.run("-c", "-f")
	}
	_ = os.Remove(uiPNGPath)
	_ = os.Remove(uiPNGPath + ".tmp")
}
