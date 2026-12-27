package main

import (
	"encoding/binary"
	"io"
	"strings"
	"testing"
)

func TestDecodeInputEvent32Bit(t *testing.T) {
	b := make([]byte, 16)
	binary.LittleEndian.PutUint32(b[0:], uint32(^uint32(1)))
	binary.LittleEndian.PutUint32(b[4:], 123)
	binary.LittleEndian.PutUint16(b[8:], EV_ABS)
	binary.LittleEndian.PutUint16(b[10:], ABS_MT_POSITION_X)
	binary.LittleEndian.PutUint32(b[12:], uint32(^uint32(41)))
	e, err := DecodeInputEvent(b)
	if err != nil || e.Sec != -2 || e.Usec != 123 || e.Type != EV_ABS || e.Code != ABS_MT_POSITION_X || e.Value != -42 {
		t.Fatalf("decoded=%+v err=%v", e, err)
	}
}
func TestReadInputEventPartialEOF(t *testing.T) {
	_, err := ReadInputEvent(strings.NewReader("short"))
	if err != io.ErrUnexpectedEOF {
		t.Fatalf("got %v", err)
	}
}
func TestDecodeInputEventShort(t *testing.T) {
	_, err := DecodeInputEvent(make([]byte, 15))
	if err != io.ErrUnexpectedEOF {
		t.Fatalf("got %v", err)
	}
}
