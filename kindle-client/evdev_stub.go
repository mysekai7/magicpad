//go:build !linux

package main

import (
	"fmt"
	"os"
)

func FindInputDevice(want string) (string, error) {
	return "", fmt.Errorf("input device discovery unsupported on this platform")
}
func GrabInput(*os.File) error   { return nil }
func UngrabInput(*os.File) error { return nil }
