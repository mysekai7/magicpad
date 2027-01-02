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
const petStripPNGPath = "/tmp/magicpad_pet_strip.png"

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

type renderScope int

const (
	renderNone renderScope = iota
	renderPetStrip
	renderPetStripFlash
	renderFullScreen
	renderFullScreenFlash
)

type renderRequest struct {
	scope     renderScope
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
	reqCh                  chan renderRequest // retained for old in-package callers
	wakeCh                 chan struct{}
	pendingScope           renderScope
	pendingNow             time.Time
	pendingTelemetry       bool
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
	petSim                 *PetSimulator
	runner                 func(path string, args ...string) error
	stripPartialCount      int
	stripCleanupEvery      int
}

func NewDisplay(enabled bool) *Display {
	return &Display{
		enabled:           enabled,
		path:              "/mnt/us/usbnet/bin/fbink",
		fbRotatePath:      "/sys/class/graphics/fb0/rotate",
		lightLabel:        LightLow.Label(),
		loc:               time.FixedZone("LOCAL", 8*3600),
		petEnabled:        true,
		petSim:            NewPetSimulator(90),
		stripCleanupEvery: 32,
		wakeCh:            make(chan struct{}, 1),
		runner: func(path string, args ...string) error {
			if _, err := os.Stat(path); err != nil {
				return err
			}
			return exec.Command(path, args...).Run()
		},
	}
}

func (d *Display) SetPetEnabled(enabled bool) {
	d.mu.Lock()
	d.petEnabled = enabled
	if !enabled && d.petSim != nil {
		d.petSim.resetForWidth(d.petSim.w)
	}
	started := d.started
	d.mu.Unlock()
	if started {
		d.enqueue(renderFullScreen, time.Now(), false)
	}
}

func (d *Display) NoteActivity(now time.Time) {
	d.NoteTouchAt(now, 0, false)
}

func (d *Display) NoteTouchAt(now time.Time, touchX int, hasX bool) {
	d.mu.Lock()
	d.lastTouchAt = now
	active := d.started && d.petEnabled && d.powerState == PowerActive
	wake := active && d.lastRenderedPetMood == PetMoodSleep
	changed := false
	if active && d.petSim != nil {
		d.petSim.SyncContext(d.petContextLocked(now), now)
		changed = d.petSim.Poke(now, touchX, hasX, d.isLivelyLocked())
	}
	d.mu.Unlock()
	if wake || changed {
		d.enqueue(renderPetStrip, now, false)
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

func (d *Display) run(args ...string) error {
	if !d.enabled {
		return nil
	}
	if d.runner != nil {
		return d.runner(d.path, args...)
	}
	if _, e := os.Stat(d.path); e != nil {
		return e
	}
	return exec.Command(d.path, args...).Run()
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

func drawOrientedPixelAt(img *image.Gray, x, y, rotate int, origin image.Point, c uint8) {
	rx, ry := InverseTransform(x, y, rotate)
	setPixel(img, rx-origin.X, ry-origin.Y, c)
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

type uiLayout struct {
	footerY        int
	stageTop       int
	stageBottom    int
	groundY        int
	dh             int
	telemetryScale int
	rowPitch       int
	clockY         int
	dateY          int
	telemetryY     int
}

func computeUILayout(w, h int, hasTelemetry, petEnabled bool) uiLayout {
	l := uiLayout{footerY: h - 42}
	if w >= 1400 {
		l.stageTop, l.stageBottom, l.groundY = 870, 1196, 1188
		l.dh, l.telemetryScale, l.rowPitch = 290, 3, 52
	} else {
		l.stageTop, l.stageBottom, l.groundY = 1280, 1608, 1600
		l.dh, l.telemetryScale, l.rowPitch = 236, 2, 40
	}
	if petEnabled {
		if w >= 1400 {
			if hasTelemetry {
				l.clockY, l.dateY, l.telemetryY = 260, 598, 658
			} else {
				l.clockY, l.dateY = 360, 704
			}
		} else {
			if hasTelemetry {
				l.clockY, l.dateY, l.telemetryY = 500, 786, 844
			} else {
				l.clockY, l.dateY = 600, 890
			}
		}
		return l
	}
	center := (64 + l.footerY) / 2
	shift := 80
	if w < 1400 {
		shift = 60
	}
	l.clockY = center - l.dh/2 - 36
	if hasTelemetry {
		l.clockY -= shift
	}
	l.dateY = l.clockY + l.dh + 54
	l.telemetryY = l.dateY + 62
	return l
}

func petStageRawRect(rotate, stageTop, stageBottom int) image.Rectangle {
	switch rotate {
	case 90:
		return image.Rect(RawWidth-stageBottom, 0, RawWidth-stageTop, RawHeight)
	case 180:
		return image.Rect(0, RawHeight-stageBottom, RawWidth, RawHeight-stageTop)
	case 270:
		return image.Rect(stageTop, 0, stageBottom, RawHeight)
	default:
		return image.Rect(0, stageTop, RawWidth, stageBottom)
	}
}

type petStageLayout struct {
	scale, spriteW, spriteH int
	x, y                    int
	bubbleX, bubbleY        int
	bubbleW, bubbleH        int
	bubbleLeft              bool
	ballX, ballY, ballW     int
	ballH                   int
}

func solvePetStageLayout(snap PetSnapshot, w, h int) petStageLayout {
	l := computeUILayout(w, h, false, true)
	scale := petScaleForWidth(w)
	layout := petStageLayout{scale: scale, spriteW: petSpriteWidth * scale, spriteH: petSpriteHeight * scale}
	minX := 48
	maxX := w - 48 - layout.spriteW
	if maxX < minX {
		maxX = minX
	}
	layout.x = snap.X
	if layout.x < minX {
		layout.x = minX
	}
	if layout.x > maxX {
		layout.x = maxX
	}
	jump := snap.JumpY
	if jump < 0 {
		jump = 0
	}
	layout.y = l.groundY - jump - layout.spriteH
	minY := l.stageTop + 8
	if layout.y < minY {
		layout.y = minY
	}
	if snap.BallVisible {
		ballScale := 4
		if w >= 1400 {
			ballScale = 5
		}
		layout.ballW, layout.ballH = len(petBallSprite[0])*ballScale, len(petBallSprite)*ballScale
		ballMin := minX
		ballMax := w - 48 - layout.ballW
		if ballMax < ballMin {
			ballMax = ballMin
		}
		layout.ballX = snap.BallX
		if layout.ballX < ballMin {
			layout.ballX = ballMin
		}
		if layout.ballX > ballMax {
			layout.ballX = ballMax
		}
		layout.ballY = l.groundY - maxInt(0, snap.BallJumpY) - layout.ballH
	}
	if snap.Bubble != "" {
		textScale := 3
		if w >= 1400 {
			textScale = 4
		}
		padX, padY := 12, 10
		tailScale := 3
		if w >= 1400 {
			padX, padY, tailScale = 16, 12, 4
		}
		textW := len([]rune(snap.Bubble))*6*textScale - textScale
		layout.bubbleW = textW + padX*2
		layout.bubbleH = 7*textScale + padY*2
		minBubbleX := 36
		maxBubbleX := w - 36
		layout.bubbleX = layout.x + layout.spriteW + 28
		if layout.bubbleX+layout.bubbleW > maxBubbleX {
			layout.bubbleLeft = true
			layout.bubbleX = layout.x - 28 - layout.bubbleW
		}
		tailWidth := 3 * tailScale
		if layout.bubbleLeft {
			if layout.bubbleX+layout.bubbleW+tailWidth > maxBubbleX {
				layout.bubbleX = maxBubbleX - tailWidth - layout.bubbleW
			}
		} else if layout.bubbleX < minBubbleX+tailWidth {
			layout.bubbleX = minBubbleX + tailWidth
		}
		if layout.bubbleX < minBubbleX {
			layout.bubbleX = minBubbleX
		}
		if layout.bubbleX+layout.bubbleW > maxBubbleX {
			layout.bubbleX = maxBubbleX - layout.bubbleW
		}
		layout.bubbleY = layout.y + (layout.spriteH-layout.bubbleH)/2
		if layout.bubbleY < l.stageTop+10 {
			layout.bubbleY = l.stageTop + 10
		}
		if layout.bubbleY+layout.bubbleH > l.groundY-10 {
			layout.bubbleY = l.groundY - 10 - layout.bubbleH
		}
	}
	return layout
}

func drawOrientedLineAt(img *image.Gray, x0, y0, x1, y1, rotate int, origin image.Point, c uint8) {
	if x0 == x1 {
		for y := y0; y <= y1; y++ {
			drawOrientedPixelAt(img, x0, y, rotate, origin, c)
		}
		return
	}
	if y0 == y1 {
		for x := x0; x <= x1; x++ {
			drawOrientedPixelAt(img, x, y0, rotate, origin, c)
		}
	}
}

func fillRoundedRectAt(img *image.Gray, x, y, w, h, r, rotate int, origin image.Point, c uint8) {
	if w <= 0 || h <= 0 {
		return
	}
	if r < 0 {
		r = 0
	}
	if 2*r > w {
		r = w / 2
	}
	if 2*r > h {
		r = h / 2
	}
	r2 := r * r
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			cx, cy := 0, 0
			corner := false
			if dx < r && dy < r {
				cx, cy, corner = r-1-dx, r-1-dy, true
			} else if dx >= w-r && dy < r {
				cx, cy, corner = dx-(w-r), r-1-dy, true
			} else if dx < r && dy >= h-r {
				cx, cy, corner = r-1-dx, dy-(h-r), true
			} else if dx >= w-r && dy >= h-r {
				cx, cy, corner = dx-(w-r), dy-(h-r), true
			}
			if corner && cx*cx+cy*cy > r2 {
				continue
			}
			drawOrientedPixelAt(img, x+dx, y+dy, rotate, origin, c)
		}
	}
}

func drawTextAt(img *image.Gray, text string, x, y, scale, rotate int, origin image.Point, c uint8) int {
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
		for gy, row := range glyphs[r] {
			for gx := 0; gx < 5; gx++ {
				if row&(1<<uint(4-gx)) == 0 {
					continue
				}
				for sy := 0; sy < scale; sy++ {
					for sx := 0; sx < scale; sx++ {
						drawOrientedPixelAt(img, x+gx*scale+sx, y+gy*scale+sy, rotate, origin, c)
					}
				}
			}
		}
		x += 6 * scale
	}
	return x
}

func drawPetStage(img *image.Gray, snap PetSnapshot, w, h, rotate int, origin image.Point) {
	l := computeUILayout(w, h, false, true)
	layout := solvePetStageLayout(snap, w, h)
	drawOrientedLineAt(img, 48, l.groundY, w-49, l.groundY, rotate, origin, 195)
	sprite := petActionSprites[snap.Frame%2][snap.Action]
	if len(sprite) == 0 {
		sprite = petActionSprites[0][PetActionIdle]
	}
	for sy, row := range sprite {
		for sx, ch := range row {
			if ch != '#' && ch != '+' && ch != '-' {
				continue
			}
			col := sx
			if snap.FacingLeft {
				col = petSpriteWidth - 1 - sx
			}
			var c uint8
			switch ch {
			case '#':
				c = 24
			case '+':
				c = 115
			case '-':
				c = 185
			}
			for dy := 0; dy < layout.scale; dy++ {
				for dx := 0; dx < layout.scale; dx++ {
					drawOrientedPixelAt(img, layout.x+col*layout.scale+dx, layout.y+sy*layout.scale+dy, rotate, origin, c)
				}
			}
		}
	}
	if snap.BallVisible && layout.ballW > 0 {
		ballScale := layout.ballW / len(petBallSprite[0])
		for sy, row := range petBallSprite {
			for sx, ch := range row {
				if ch == '.' {
					continue
				}
				c := uint8(24)
				if ch == '+' {
					c = 115
				}
				if ch == '-' {
					c = 185
				}
				for dy := 0; dy < ballScale; dy++ {
					for dx := 0; dx < ballScale; dx++ {
						drawOrientedPixelAt(img, layout.ballX+sx*ballScale+dx, layout.ballY+sy*ballScale+dy, rotate, origin, c)
					}
				}
			}
		}
	}
	if snap.Bubble == "" || layout.bubbleW <= 0 {
		return
	}
	textScale := 3
	tailScale := 3
	padY := 10
	if w >= 1400 {
		textScale, tailScale, padY = 4, 4, 12
	}
	tailColor, textColor := uint8(130), uint8(45)
	if snap.Inverted {
		tailColor, textColor = 30, 245
		fillRoundedRectAt(img, layout.bubbleX, layout.bubbleY, layout.bubbleW, layout.bubbleH, 10, rotate, origin, 30)
	} else {
		fillRoundedRectAt(img, layout.bubbleX, layout.bubbleY, layout.bubbleW, layout.bubbleH, 10, rotate, origin, 130)
		fillRoundedRectAt(img, layout.bubbleX+3, layout.bubbleY+3, layout.bubbleW-6, layout.bubbleH-6, 7, rotate, origin, 250)
	}
	tailMid := layout.bubbleY + layout.bubbleH/2
	for step := 0; step < 3; step++ {
		half := (2 - step) * tailScale
		var tx int
		if layout.bubbleLeft {
			tx = layout.bubbleX + layout.bubbleW + step*tailScale
		} else {
			tx = layout.bubbleX - (step+1)*tailScale
		}
		for y := tailMid - half; y < tailMid+half+tailScale; y++ {
			for dx := 0; dx < tailScale; dx++ {
				drawOrientedPixelAt(img, tx+dx, y, rotate, origin, tailColor)
			}
		}
	}
	textW := len([]rune(snap.Bubble))*6*textScale - textScale
	drawTextAt(img, snap.Bubble, layout.bubbleX+(layout.bubbleW-textW)/2, layout.bubbleY+padY, textScale, rotate, origin, textColor)
}

func renderPetStripImage(path string, rotate int, snap PetSnapshot) (image.Rectangle, error) {
	_, _, w, h := Transform(0, 0, rotate)
	l := computeUILayout(w, h, false, true)
	rawRect := petStageRawRect(rotate, l.stageTop, l.stageBottom)
	img := image.NewGray(image.Rect(0, 0, rawRect.Dx(), rawRect.Dy()))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for y := l.stageTop; y < l.stageBottom; y++ {
		drawOrientedPixelAt(img, 0, y, rotate, rawRect.Min, 190)
		drawOrientedPixelAt(img, w-1, y, rotate, rawRect.Min, 190)
	}
	drawPetStage(img, snap, w, h, rotate, rawRect.Min)
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return rawRect, err
	}
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return rawRect, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return rawRect, err
	}
	return rawRect, os.Rename(tmp, path)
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
	return renderUIImageWithSnapshot(path, rotate, connected, linkLabel, lightLabel, telemetry, battery, powerState, now, petEnabled, startedAt, lastTouchAt, PetSnapshot{}, false)
}

func renderUIImageWithSnapshot(path string, rotate int, connected bool, linkLabel string, lightLabel string, telemetry *Telemetry, battery BatteryInfo, powerState PowerState, now time.Time, petEnabled bool, startedAt, lastTouchAt time.Time, snap PetSnapshot, hasSnapshot bool) error {
	img := image.NewGray(image.Rect(0, 0, RawWidth, RawHeight))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	_, _, w, h := Transform(0, 0, rotate)
	for x := 0; x < w; x++ {
		drawOrientedPixel(img, x, 0, rotate, 190)
		drawOrientedPixel(img, x, h-1, rotate, 190)
	}
	for y := 0; y < h; y++ {
		drawOrientedPixel(img, 0, y, rotate, 190)
		drawOrientedPixel(img, w-1, y, rotate, 190)
	}
	status := "RECONNECTING"
	statusColor := uint8(140)
	if powerState == PowerDisconnectedStandby {
		status, statusColor = "STANDBY", 100
	} else if connected {
		status = "CONNECTED"
		if linkLabel != "" {
			status = linkLabel + " CONNECTED"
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
	layout := computeUILayout(w, h, telemetry != nil, petEnabled)
	if !hasSnapshot {
		// The legacy helper keeps its historical centered clock contract. The
		// live Display path supplies a simulator snapshot and uses the runway layout.
		layout = computeUILayout(w, h, telemetry != nil, false)
	}
	dw, stroke, gap, colonW := 165, 28, 42, 74
	if w < 1400 {
		dw, stroke, gap, colonW = 132, 24, 32, 60
	}
	totalClockW := 4*dw + 2*gap + colonW + 2*26
	clockX := (w - totalClockW) / 2
	hour, minute := now.Hour(), now.Minute()
	x := clockX
	drawClockDigit(img, hour/10, x, layout.clockY, dw, layout.dh, stroke, rotate, 18)
	x += dw + gap
	drawClockDigit(img, hour%10, x, layout.clockY, dw, layout.dh, stroke, rotate, 18)
	x += dw + 26
	drawClockColon(img, x+colonW/2, layout.clockY, layout.dh, stroke, rotate, 45)
	x += colonW + 26
	drawClockDigit(img, minute/10, x, layout.clockY, dw, layout.dh, stroke, rotate, 18)
	x += dw + gap
	drawClockDigit(img, minute%10, x, layout.clockY, dw, layout.dh, stroke, rotate, 18)
	weekdays := [...]string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}
	dateStr := fmt.Sprintf("%04d-%02d-%02d   %s", now.Year(), int(now.Month()), now.Day(), weekdays[int(now.Weekday())])
	drawCentered(img, dateStr, 0, w, layout.dateY, 4, rotate, 90)
	if telemetry != nil {
		rows := telemetryRows(*telemetry, w)
		maxBottom := layout.footerY - 14
		if petEnabled && hasSnapshot {
			maxBottom = layout.stageTop - 14
		}
		for i, row := range rows {
			y := layout.telemetryY + i*layout.rowPitch
			if y+7*layout.telemetryScale+12 >= maxBottom {
				break
			}
			drawTelemetryRow(img, row, w, y, layout.telemetryScale, rotate)
		}
	}
	if petEnabled {
		if !hasSnapshot {
			pet := DerivePetState(connected, powerState, telemetry, battery, now, startedAt, lastTouchAt)
			drawPet(img, pet, w, layout.clockY, rotate)
		} else {
			drawPetStage(img, snap, w, h, rotate, image.Point{})
		}
	}
	drawCentered(img, "2F: SCROLL / DRAG WINDOW   GRAB: APPS   KEYS: L(DRAG)/R   HOLD BOTH: EXIT", 0, w, layout.footerY, 2, rotate, 150)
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

func (d *Display) isLivelyLocked() bool {
	return d.powerState == PowerActive && (d.linkLabel == "USB" || (d.battery.USBKnown && d.battery.USBOnline) || d.battery.Charging || d.battery.ExternalPower)
}

func (d *Display) petContextLocked(now time.Time) PetContext {
	return PetContext{Connected: d.status, LinkLabel: d.linkLabel, PowerState: d.powerState, Telemetry: d.telemetry, Battery: d.battery, Now: now, StartedAt: d.startedAt, LastTouchAt: d.lastTouchAt, Lively: d.isLivelyLocked()}
}

func (d *Display) petSnapshotLocked(now time.Time) PetSnapshot {
	if d.petSim == nil {
		d.petSim = NewPetSimulator(d.rotate)
	}
	ctx := d.petContextLocked(now)
	d.petSim.SyncContext(ctx, now)
	state := DerivePetState(d.status, d.powerState, d.telemetry, d.battery, now, d.startedAt, d.lastTouchAt)
	return d.petSim.Snapshot(state.Bubble, state.Inverted)
}

func (d *Display) nextPetAnimationDelay(now time.Time) time.Duration {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.petEnabled || d.powerState != PowerActive || !d.isLivelyLocked() || d.petSim == nil || d.petSim.IsSleeping() {
		return 0
	}
	return d.petSim.NextDelay(now, true)
}

func (d *Display) advancePetLocked(now time.Time) bool {
	if d.petSim == nil || !d.petEnabled || d.powerState != PowerActive || !d.isLivelyLocked() {
		return false
	}
	d.petSim.SyncContext(d.petContextLocked(now), now)
	return d.petSim.Advance(now, true)
}

func (d *Display) renderSync(scope renderScope, now time.Time, telemetryRender bool) {
	if !d.enabled || scope == renderNone {
		return
	}
	d.mu.Lock()
	rotate, status, linkLabel, lightLabel, loc, telemetry := d.rotate, d.status, d.linkLabel, d.lightLabel, d.loc, d.telemetry
	battery, powerState := d.battery, d.powerState
	petEnabled, startedAt, lastTouchAt := d.petEnabled, d.startedAt, d.lastTouchAt
	snap := PetSnapshot{}
	if petEnabled {
		snap = d.petSnapshotLocked(now)
	}
	d.mu.Unlock()
	if loc == nil {
		loc = time.Local
	}
	if powerState == PowerLowBatterySleep {
		return
	}
	localNow := now.In(loc)
	if scope == renderPetStrip || scope == renderPetStripFlash {
		rawRect, err := renderPetStripImage(petStripPNGPath, rotate, snap)
		if err != nil {
			return
		}
		args := []string{"-q"}
		d.mu.Lock()
		flash := scope == renderPetStripFlash
		if !flash && d.stripPartialCount >= d.stripCleanupEvery {
			flash = true
		}
		if flash {
			args = append(args, "-f")
		}
		d.mu.Unlock()
		args = append(args, "-g", fmt.Sprintf("file=%s,x=%d,y=%d", petStripPNGPath, rawRect.Min.X, rawRect.Min.Y))
		err = d.run(args...)
		d.mu.Lock()
		if err == nil {
			if flash {
				d.stripPartialCount = 0
			} else {
				d.stripPartialCount++
			}
			if petEnabled {
				pet := DerivePetState(status, powerState, telemetry, battery, localNow, startedAt, lastTouchAt)
				d.lastRenderedPetMood, d.lastRenderedPetBubble = pet.Mood, pet.Bubble
			}
		}
		d.mu.Unlock()
		return
	}
	flash := scope == renderFullScreenFlash
	if err := renderUIImageWithSnapshot(uiPNGPath, rotate, status, linkLabel, lightLabel, telemetry, battery, powerState, localNow, petEnabled, startedAt, lastTouchAt, snap, petEnabled); err != nil {
		return
	}
	args := []string{"-q"}
	if flash {
		args = append(args, "-c", "-f")
	}
	args = append(args, "-g", "file="+uiPNGPath)
	if err := d.run(args...); err != nil {
		return
	}
	d.mu.Lock()
	d.stripPartialCount = 0
	if petEnabled {
		pet := DerivePetState(status, powerState, telemetry, battery, localNow, startedAt, lastTouchAt)
		d.lastRenderedPetMood, d.lastRenderedPetBubble = pet.Mood, pet.Bubble
	}
	if telemetry != nil && telemetryRender {
		d.lastTelemetryRender = now
		d.lastAlertSignature = telemetryAlertSignature(*telemetry)
	}
	if battery.Known && battery.Capacity >= 0 {
		d.lastBatteryRender, d.lastRenderedBatteryCap, d.lastRenderedBatteryOK = now, battery.Capacity, true
	}
	d.mu.Unlock()
}

func (d *Display) dequeuePending() (renderScope, time.Time, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	scope, now, telemetry := d.pendingScope, d.pendingNow, d.pendingTelemetry
	d.pendingScope, d.pendingTelemetry = renderNone, false
	return scope, now, telemetry
}

func (d *Display) enqueue(scope renderScope, now time.Time, telemetry bool) {
	if !d.enabled || scope == renderNone {
		return
	}
	d.mu.Lock()
	if !d.started || d.stopped {
		d.mu.Unlock()
		return
	}
	if scope > d.pendingScope {
		d.pendingScope = scope
	}
	d.pendingNow = now
	d.pendingTelemetry = d.pendingTelemetry || telemetry
	wake := d.wakeCh
	legacy := d.reqCh
	d.mu.Unlock()
	if legacy != nil {
		select {
		case legacy <- renderRequest{scope: scope, now: now, telemetry: telemetry}:
		default:
		}
	}
	select {
	case wake <- struct{}{}:
	default:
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
	d.petSim = NewPetSimulator(rotate)
	d.normalizeFBRotation()
	if d.enabled && !d.started {
		d.reqCh = make(chan renderRequest, 1)
		if d.wakeCh == nil {
			d.wakeCh = make(chan struct{}, 1)
		}
		d.stopCh = make(chan struct{})
		d.doneCh = make(chan struct{})
		d.started = true
		go d.worker()
	}
	started := d.started
	d.mu.Unlock()
	if started {
		d.enqueue(renderFullScreenFlash, time.Now(), false)
	}
}

func (d *Display) worker() {
	defer close(d.doneCh)
	var animTimer *time.Timer
	var animCh <-chan time.Time
	stopAnim := func() {
		if animTimer != nil {
			if !animTimer.Stop() {
				select {
				case <-animTimer.C:
				default:
				}
			}
			animTimer = nil
			animCh = nil
		}
	}
	defer stopAnim()
	resync := func() {
		stopAnim()
		delay := d.nextPetAnimationDelay(time.Now())
		if delay > 0 {
			animTimer = time.NewTimer(delay)
			animCh = animTimer.C
		}
	}
	resync()
	for {
		select {
		case <-d.stopCh:
			return
		case <-d.wakeCh:
			scope, now, telemetry := d.dequeuePending()
			if scope != renderNone {
				d.renderSync(scope, now, telemetry)
			}
			resync()
		case now := <-animCh:
			d.mu.Lock()
			changed := d.advancePetLocked(now)
			active := d.powerState == PowerActive
			flash := d.stripPartialCount >= d.stripCleanupEvery
			d.mu.Unlock()
			if changed && active {
				scope := renderPetStrip
				if flash {
					scope = renderPetStripFlash
				}
				d.enqueue(scope, now, false)
			}
			resync()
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
		d.enqueue(renderFullScreen, time.Now(), false)
	}
}

func (d *Display) Status(connected bool) { d.LinkStatus(connected, "") }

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
	d.status, d.linkLabel = connected, label
	if (!wasConnected && connected) || telemetryCleared {
		d.lastTelemetryRender, d.lastAlertSignature = time.Time{}, ""
	}
	d.mu.Unlock()
	d.enqueue(renderFullScreen, time.Now(), false)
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
		d.enqueue(renderFullScreen, time.Now(), true)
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
	scope := renderFullScreen
	if state == PowerActive && local.Minute() == 0 {
		scope = renderFullScreenFlash
	}
	d.enqueue(scope, now, false)
}

func (d *Display) SetPowerState(state PowerState) {
	d.mu.Lock()
	previous := d.powerState
	d.powerState = state
	started := d.started
	wake := d.wakeCh
	d.mu.Unlock()
	if !started || previous == state {
		return
	}
	if state == PowerLowBatterySleep {
		// Wake worker without enqueueing a render so any active animation timer stops immediately.
		select {
		case wake <- struct{}{}:
		default:
		}
		return
	}
	if previous == PowerDisconnectedStandby || previous == PowerLowBatterySleep {
		d.enqueue(renderFullScreenFlash, time.Now(), false)
		return
	}
	if state == PowerDisconnectedStandby || state == PowerWirelessIdle || previous == PowerWirelessIdle {
		d.enqueue(renderFullScreen, time.Now(), false)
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
	started, state := d.started, d.powerState
	d.mu.Unlock()
	if !started || state == PowerLowBatterySleep {
		return
	}
	should := chargingChanged || lowAlertChanged
	if state == PowerActive {
		should = should || firstKnown || (capacityChanged && due)
	}
	if should {
		d.enqueue(renderFullScreen, time.Now(), false)
	}
}

func (d *Display) Stop() {
	d.mu.Lock()
	wasStarted := d.started && !d.stopped
	d.stopped = true
	stopCh, doneCh := d.stopCh, d.doneCh
	d.mu.Unlock()
	if wasStarted {
		close(stopCh)
		<-doneCh
	}
	d.mu.Lock()
	d.restoreFBRotation()
	d.mu.Unlock()
	if d.enabled {
		_ = d.run("-c", "-f")
	}
	for _, path := range []string{uiPNGPath, uiPNGPath + ".tmp", petStripPNGPath, petStripPNGPath + ".tmp"} {
		_ = os.Remove(path)
	}
}
