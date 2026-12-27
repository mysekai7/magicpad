package main

import (
	"encoding/binary"
	"fmt"
	"io"
)

type InputEvent struct {
	Sec   int32
	Usec  int32
	Type  uint16
	Code  uint16
	Value int32
}

func DecodeInputEvent(b []byte) (InputEvent, error) {
	if len(b) < 16 {
		return InputEvent{}, io.ErrUnexpectedEOF
	}
	return InputEvent{int32(binary.LittleEndian.Uint32(b[0:4])), int32(binary.LittleEndian.Uint32(b[4:8])), binary.LittleEndian.Uint16(b[8:10]), binary.LittleEndian.Uint16(b[10:12]), int32(binary.LittleEndian.Uint32(b[12:16]))}, nil
}
func ReadInputEvent(r io.Reader) (InputEvent, error) {
	var b [16]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return InputEvent{}, err
	}
	return DecodeInputEvent(b[:])
}
func (e InputEvent) String() string {
	return fmt.Sprintf("%d.%06d type=%d code=%d value=%d", e.Sec, e.Usec, e.Type, e.Code, e.Value)
}

const (
	EV_SYN             = 0
	EV_KEY             = 1
	EV_ABS             = 3
	SYN_REPORT         = 0
	SYN_DROPPED        = 3
	ABS_MT_SLOT        = 0x2f
	ABS_MT_POSITION_X  = 0x35
	ABS_MT_POSITION_Y  = 0x36
	ABS_MT_TRACKING_ID = 0x39
	ABS_MT_PRESSURE    = 0x3a
	BTN_TOOL_FINGER    = 0x145
	BTN_TOOL_DOUBLETAP = 0x14d
	BTN_TOOL_TRIPLETAP = 0x14e
	KEY_PAGEUP         = 104
	KEY_PAGEDOWN       = 109
)
