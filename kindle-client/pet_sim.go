package main

import (
	"math/rand"
	"time"
)

// PetContext is the state observed by the runway simulator.
type PetContext struct {
	Connected   bool
	LinkLabel   string
	PowerState  PowerState
	Telemetry   *Telemetry
	Battery     BatteryInfo
	Now         time.Time
	StartedAt   time.Time
	LastTouchAt time.Time
	Lively      bool
}

// PetSimulator is a deterministic, caller-owned Q-cat state machine.
type PetSimulator struct {
	w, spriteW               int
	minX, maxX               int
	x                        int
	facingLeft               bool
	action                   PetAction
	frame                    int
	jumpY                    int
	ballVisible              bool
	ballX, ballVX, ballJumpY int
	stepsRemaining           int
	nextTransitionAt         time.Time
	lastStepAt               time.Time
	lastPokeAt               time.Time
	overrideAlertKey         string
	lastMood                 PetMood
	rng                      *rand.Rand
	randIntn                 func(int) int
	initialized              bool
	touchedUntil             time.Time
	wakeBurst                bool
	lastContextMinute        int
	hasStepAt                bool
	hasPoke                  bool
}

func NewPetSimulator(rotates ...int) *PetSimulator {
	w := 1264
	rotate := 0
	if len(rotates) > 0 {
		rotate = rotates[0]
	}
	if rotate == 90 || rotate == 270 {
		w = 1680
	}
	s := &PetSimulator{w: w, rng: rand.New(rand.NewSource(1)), action: PetActionIdle}
	s.resetForWidth(w)
	return s
}

func (s *PetSimulator) resetForWidth(w int) {
	s.w = w
	s.spriteW = petSpriteWidth * petScaleForWidth(w)
	s.minX = 48
	s.maxX = w - 48 - s.spriteW
	if s.maxX < s.minX {
		s.maxX = s.minX
	}
	s.x = (s.minX + s.maxX) / 2
	s.action = PetActionIdle
	s.frame = 0
	s.jumpY = 0
	s.ballVisible = false
	s.ballX, s.ballVX, s.ballJumpY = 0, 0, 0
	s.stepsRemaining = 0
	s.nextTransitionAt = time.Time{}
	s.lastStepAt = time.Time{}
	s.lastPokeAt = time.Time{}
	s.overrideAlertKey = ""
	s.lastMood = PetMoodIdle
	s.touchedUntil = time.Time{}
	s.wakeBurst = false
	s.hasStepAt = false
	s.hasPoke = false
	s.initialized = true
}

func (s *PetSimulator) SetRandIntn(f func(int) int) {
	if f != nil {
		s.randIntn = f
	}
}

func (s *PetSimulator) random(n int) int {
	if n <= 0 {
		return 0
	}
	if s.randIntn != nil {
		v := s.randIntn(n)
		if v < 0 {
			return 0
		}
		return v % n
	}
	if s.rng == nil {
		s.rng = rand.New(rand.NewSource(1))
	}
	return s.rng.Intn(n)
}

func petScaleForWidth(w int) int {
	if w >= 1400 {
		return 9
	}
	return 8
}

func petBallSizeForWidth(w int) int {
	if w >= 1400 {
		return len(petBallSprite[0]) * 5
	}
	return len(petBallSprite[0]) * 4
}

func (s *PetSimulator) clampCatX(x int) int {
	if s.maxX < s.minX {
		return s.minX
	}
	if x < s.minX {
		return s.minX
	}
	if x > s.maxX {
		return s.maxX
	}
	return x
}

func (s *PetSimulator) livelyContext(ctx PetContext) bool {
	if ctx.Lively {
		return true
	}
	return ctx.PowerState == PowerActive && (ctx.LinkLabel == "USB" || ctx.Battery.Charging || ctx.Battery.ExternalPower || (ctx.Battery.USBKnown && ctx.Battery.USBOnline))
}

func (s *PetSimulator) IsSleeping() bool { return s.action == PetActionSleep }

func (s *PetSimulator) inAutonomousBurst() bool {
	if s.wakeBurst {
		return true
	}
	switch s.action {
	case PetActionWalk, PetActionHop, PetActionPlayBall, PetActionStretch, PetActionGroom:
		return s.stepsRemaining > 0
	default:
		return false
	}
}

func (s *PetSimulator) SyncContext(ctx PetContext, now time.Time) bool {
	if !s.initialized {
		if s.w <= 0 {
			s.w = 1264
		}
		s.resetForWidth(s.w)
	}
	if ctx.Now.IsZero() {
		ctx.Now = now
	}
	state := DerivePetState(ctx.Connected, ctx.PowerState, ctx.Telemetry, ctx.Battery, now, ctx.StartedAt, ctx.LastTouchAt)
	lively := s.livelyContext(ctx)
	if state.Mood == PetMoodCoding && !lively && s.lastContextMinute != now.Minute() {
		s.lastContextMinute = now.Minute()
		s.frame ^= 1
	}
	if state.Mood == PetMoodAlertFail || state.Mood == PetMoodAlertWait {
		key := state.Mood.String() + "|" + state.Bubble
		changed := s.action != actionForMood(state.Mood) || s.overrideAlertKey != key
		s.ballVisible = false
		s.wakeBurst = false
		if s.overrideAlertKey != key {
			s.overrideAlertKey = key
			s.action = actionForMood(state.Mood)
			s.frame = 0
			s.jumpY = 36
			s.stepsRemaining = 1
			s.lastStepAt, s.hasStepAt = now, true
		} else if s.action != actionForMood(state.Mood) {
			s.action = actionForMood(state.Mood)
			s.frame = 0
			s.jumpY = 0
		}
		s.lastMood = state.Mood
		return changed
	}
	if state.Mood == PetMoodLowBat || state.Mood == PetMoodSleep || state.Mood == PetMoodCoding {
		key := state.Mood.String()
		changed := s.action != actionForMood(state.Mood) || s.overrideAlertKey != key
		s.ballVisible = false
		s.wakeBurst = false
		if state.Mood == PetMoodSleep || state.Mood == PetMoodLowBat {
			s.jumpY = 0
			s.stepsRemaining = 0
		}
		if state.Mood == PetMoodCoding {
			s.jumpY = 0
			s.stepsRemaining = 0
		}
		if s.overrideAlertKey != key {
			s.overrideAlertKey = key
			s.action = actionForMood(state.Mood)
			s.frame = state.Frame % 2
			s.lastStepAt, s.hasStepAt = now, true
		}
		s.lastMood = state.Mood
		return changed
	}
	// Exiting an override state back into autonomous life.
	if s.overrideAlertKey != "" {
		s.overrideAlertKey = ""
		if !s.wakeBurst {
			if state.Mood == PetMoodHappy {
				s.action = PetActionHappy
			} else {
				s.action = PetActionIdle
			}
			s.frame = 0
			s.jumpY = 0
			s.stepsRemaining = 0
			s.lastStepAt, s.hasStepAt = now, true
			s.nextTransitionAt = now.Add(time.Duration(5+s.random(5)) * time.Second)
		}
		s.lastMood = state.Mood
		return true
	}
	// Preserve active wake hop or autonomous bursts; never clobber them with Idle/Happy.
	if s.inAutonomousBurst() {
		s.lastMood = state.Mood
		return false
	}
	if s.nextTransitionAt.IsZero() {
		s.nextTransitionAt = now.Add(time.Duration(5+s.random(5)) * time.Second)
		s.lastStepAt, s.hasStepAt = now, true
		s.lastMood = state.Mood
		return true
	}
	if s.lastMood != state.Mood {
		s.lastMood = state.Mood
		if state.Mood == PetMoodHappy {
			s.action = PetActionHappy
		} else {
			s.action = PetActionIdle
		}
		return true
	}
	return false
}

func actionForMood(m PetMood) PetAction {
	switch m {
	case PetMoodHappy:
		return PetActionHappy
	case PetMoodCoding:
		return PetActionCoding
	case PetMoodSleep:
		return PetActionSleep
	case PetMoodLowBat:
		return PetActionLowBat
	case PetMoodAlertWait:
		return PetActionAlertWait
	case PetMoodAlertFail:
		return PetActionAlertFail
	default:
		return PetActionIdle
	}
}

func (s *PetSimulator) Poke(now time.Time, touchX int, hasX bool, lively bool) bool {
	if s.action == PetActionSleep {
		s.action = PetActionHappy
		s.frame = 0
		s.jumpY = 32
		s.stepsRemaining = 1
		s.lastStepAt, s.hasStepAt = now, true
		s.nextTransitionAt = time.Time{}
		s.overrideAlertKey = ""
		s.lastPokeAt, s.hasPoke = now, true
		s.touchedUntil = now.Add(90 * time.Second)
		s.wakeBurst = true
		return true
	}
	if s.action == PetActionAlertFail || s.action == PetActionAlertWait || s.action == PetActionLowBat || s.action == PetActionCoding {
		return false
	}
	if s.hasPoke && now.Sub(s.lastPokeAt) < 4*time.Second {
		return false
	}
	s.lastPokeAt, s.hasPoke = now, true
	s.touchedUntil = now.Add(90 * time.Second)
	s.wakeBurst = false
	s.ballVisible = false
	if hasX && absInt(touchX-(s.x+s.spriteW/2)) > 120 {
		s.facingLeft = touchX < s.x+s.spriteW/2
		s.action = PetActionWalk
		s.stepsRemaining = 3 + s.random(3)
	} else {
		s.action = PetActionHop
		s.stepsRemaining = 4
	}
	s.frame = 0
	s.jumpY = 0
	s.lastStepAt, s.hasStepAt = now, true
	s.nextTransitionAt = time.Time{}
	if !lively {
		s.frame = 1
		if s.action == PetActionWalk {
			step := 48
			if s.w < 1400 {
				step = 36
			}
			s.x = s.clampCatX(s.x + boolStep(s.facingLeft, -step, step))
		}
		s.stepsRemaining = 0
		return true
	}
	return true
}

func (s *PetSimulator) Advance(now time.Time, lively bool) bool {
	if !lively || s.action == PetActionSleep || s.action == PetActionLowBat {
		return false
	}
	if s.wakeBurst {
		if !s.hasStepAt || now.Sub(s.lastStepAt) < 600*time.Millisecond {
			return false
		}
		s.wakeBurst = false
		s.jumpY = 0
		s.stepsRemaining = 0
		s.action = PetActionHappy
		s.frame = 0
		s.lastStepAt, s.hasStepAt = now, true
		s.nextTransitionAt = now.Add(5 * time.Second)
		return true
	}
	if s.action == PetActionAlertWait || s.action == PetActionAlertFail {
		if s.stepsRemaining <= 0 || !s.hasStepAt || now.Sub(s.lastStepAt) < 450*time.Millisecond {
			return false
		}
		s.jumpY = 0
		s.frame = 1
		s.stepsRemaining = 0
		s.lastStepAt, s.hasStepAt = now, true
		return true
	}
	if s.action == PetActionCoding {
		if !s.hasStepAt || now.Sub(s.lastStepAt) < 3*time.Second {
			return false
		}
		s.lastStepAt, s.hasStepAt = now, true
		s.frame ^= 1
		return true
	}
	if !s.hasStepAt {
		s.lastStepAt, s.hasStepAt = now, true
	}
	if s.action == PetActionIdle || s.action == PetActionHappy {
		if !s.nextTransitionAt.IsZero() && now.Before(s.nextTransitionAt) {
			return false
		}
		s.action = []PetAction{PetActionWalk, PetActionHop, PetActionPlayBall, PetActionStretch, PetActionGroom}[s.random(5)]
		s.stepsRemaining = 4 + s.random(4)
		if s.action == PetActionHop {
			s.stepsRemaining = 4
		}
		s.frame = 0
		s.jumpY = 0
		s.ballVisible = false
		s.nextTransitionAt = time.Time{}
		s.lastStepAt, s.hasStepAt = now, true
		return true
	}
	if now.Sub(s.lastStepAt) < 600*time.Millisecond {
		return false
	}
	s.lastStepAt, s.hasStepAt = now, true
	switch s.action {
	case PetActionWalk:
		step := 48
		if s.w < 1400 {
			step = 36
		}
		nextX := s.x + boolStep(s.facingLeft, -step, step)
		if nextX <= s.minX {
			s.x, s.facingLeft = s.minX, false
		} else if nextX >= s.maxX {
			s.x, s.facingLeft = s.maxX, true
		} else {
			s.x = nextX
		}
		s.frame = (s.frame + 1) % 2
		s.stepsRemaining--
	case PetActionHop:
		jump := []int{0, 50, 26, 0}
		s.frame++
		idx := s.frame
		if idx >= len(jump) {
			idx = len(jump) - 1
		}
		s.jumpY = jump[idx]
		if idx == 1 || idx == 2 {
			hopX := 24
			if s.w < 1400 {
				hopX = 18
			}
			s.x = s.clampCatX(s.x + boolStep(s.facingLeft, -hopX, hopX))
		}
		s.stepsRemaining--
		if s.frame >= len(jump)-1 || s.stepsRemaining <= 0 {
			s.frame = 0
			s.jumpY = 0
			s.stepsRemaining = 0
		}
	case PetActionPlayBall:
		ballSize := petBallSizeForWidth(s.w)
		ballMin, ballMax := s.minX, s.w-48-ballSize
		if ballMax < ballMin {
			ballMax = ballMin
		}
		if !s.ballVisible {
			s.ballVisible = true
			s.ballVX = boolStep(s.facingLeft, -36, 36)
			s.ballX = s.x + boolStep(s.facingLeft, -ballSize-24, s.spriteW+24)
			if s.ballX < ballMin {
				s.ballX = ballMin
				s.ballVX = 36
			} else if s.ballX > ballMax {
				s.ballX = ballMax
				s.ballVX = -36
			}
			s.ballJumpY = 16
		}
		// Move ball and bounce cleanly off runway walls.
		s.ballX += s.ballVX
		if s.ballX <= ballMin {
			s.ballX = ballMin
			s.ballVX = absInt(s.ballVX)
		} else if s.ballX >= ballMax {
			s.ballX = ballMax
			s.ballVX = -absInt(s.ballVX)
		}
		// Cat chases toward the yarn ball and bats it when close.
		catCenter := s.x + s.spriteW/2
		ballCenter := s.ballX + ballSize/2
		chaseStep := 42
		if s.w < 1400 {
			chaseStep = 32
		}
		s.facingLeft = ballCenter < catCenter
		s.x = s.clampCatX(s.x + boolStep(s.facingLeft, -chaseStep, chaseStep))
		catCenter = s.x + s.spriteW/2
		if absInt(ballCenter-catCenter) <= s.spriteW/2+24 {
			s.ballVX = boolStep(s.facingLeft, -48, 48)
			s.ballJumpY = 28
		} else {
			s.ballJumpY = (s.frame % 2) * 14
		}
		s.frame = (s.frame + 1) % 2
		s.stepsRemaining--
	case PetActionStretch, PetActionGroom:
		s.frame = (s.frame + 1) % 2
		s.stepsRemaining--
	}
	if s.stepsRemaining <= 0 {
		if !s.touchedUntil.IsZero() && now.Before(s.touchedUntil) {
			s.action = PetActionHappy
		} else {
			s.action = PetActionIdle
		}
		s.frame = 0
		s.jumpY = 0
		s.ballVisible = false
		s.ballJumpY = 0
		s.nextTransitionAt = now.Add(time.Duration(5+s.random(5)) * time.Second)
	}
	return true
}

func (s *PetSimulator) NextDelay(now time.Time, lively bool) time.Duration {
	if !lively || s.action == PetActionSleep || s.action == PetActionLowBat {
		return 0
	}
	if s.wakeBurst {
		if !s.hasStepAt {
			return 600 * time.Millisecond
		}
		return clampDelay(600*time.Millisecond - now.Sub(s.lastStepAt))
	}
	if s.action == PetActionAlertWait || s.action == PetActionAlertFail {
		if s.stepsRemaining <= 0 || !s.hasStepAt {
			return 0
		}
		return clampDelay(450*time.Millisecond - now.Sub(s.lastStepAt))
	}
	if s.action == PetActionCoding {
		if !s.hasStepAt {
			return 3 * time.Second
		}
		return clampDelay(3*time.Second - now.Sub(s.lastStepAt))
	}
	if s.action == PetActionIdle || s.action == PetActionHappy {
		if s.nextTransitionAt.IsZero() {
			return 0
		}
		return clampDelay(s.nextTransitionAt.Sub(now))
	}
	if !s.hasStepAt {
		return 600 * time.Millisecond
	}
	return clampDelay(600*time.Millisecond - now.Sub(s.lastStepAt))
}

func clampDelay(d time.Duration) time.Duration {
	if d < time.Millisecond {
		return time.Millisecond
	}
	return d
}

func (s *PetSimulator) Snapshot(bubble string, inverted bool) PetSnapshot {
	return PetSnapshot{
		Action:      s.action,
		Frame:       s.frame % 2,
		X:           s.x,
		JumpY:       s.jumpY,
		FacingLeft:  s.facingLeft,
		Bubble:      bubble,
		Inverted:    inverted,
		BallVisible: s.ballVisible,
		BallX:       s.ballX,
		BallJumpY:   s.ballJumpY,
	}
}

func boolStep(left bool, negative, positive int) int {
	if left {
		return negative
	}
	return positive
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
