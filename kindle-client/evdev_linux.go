//go:build linux

package main

import (
	"bytes"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const evioCGNAME = 0x81004506
const evioCGRAB = 0x40044590

func deviceName(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b := make([]byte, 256)
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), evioCGNAME, uintptr(unsafe.Pointer(&b[0]))); errno != 0 {
		return "", errno
	}
	return string(bytes.TrimRight(b, "\x00")), nil
}
func FindInputDevice(want string) (string, error) {
	for i := 0; i <= 15; i++ {
		p := fmt.Sprintf("/dev/input/event%d", i)
		n, err := deviceName(p)
		if err == nil && n == want {
			return p, nil
		}
	}
	return "", fmt.Errorf("input device %q not found", want)
}
func GrabInput(f *os.File) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), evioCGRAB, uintptr(1))
	if e != 0 {
		return e
	}
	return nil
}
func UngrabInput(f *os.File) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), evioCGRAB, uintptr(0))
	if e != 0 {
		return e
	}
	return nil
}
