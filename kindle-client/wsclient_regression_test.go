package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"testing"
)

func wsServerFrame(fin bool, opcode byte, payload []byte) []byte {
	first := opcode
	if fin {
		first |= 0x80
	}
	out := []byte{first}
	n := len(payload)
	switch {
	case n < 126:
		out = append(out, byte(n))
	case n <= 65535:
		out = append(out, 126, byte(n>>8), byte(n))
	}
	return append(out, payload...)
}

func TestReadWSMessageFragmentedText(t *testing.T) {
	var b bytes.Buffer
	b.Write(wsServerFrame(false, 1, []byte(`{"v":1,"ty`)))
	b.Write(wsServerFrame(true, 0, []byte(`pe":"pong"}`)))
	typ, payload, err := readWSMessage(bufio.NewReader(&b))
	if err != nil || typ != 1 || string(payload) != `{"v":1,"type":"pong"}` {
		t.Fatalf("type=%d payload=%q err=%v", typ, payload, err)
	}
}

func TestReadWSFrameRejectsOversizedPayloadBeforeAllocation(t *testing.T) {
	var b bytes.Buffer
	header := []byte{0x81, 0x7f, 0, 0, 0, 0, 0, 0, 0, 0}
	binary.BigEndian.PutUint64(header[2:], maxWSMessageSize+1)
	b.Write(header)
	if _, _, err := readWSFrame(bufio.NewReader(&b)); err == nil {
		t.Fatal("expected oversized frame error")
	}
}
