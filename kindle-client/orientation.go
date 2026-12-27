package main

const (
	RawWidth  = 1264
	RawHeight = 1680
)

func Transform(rx, ry, rotate int) (x, y, w, h int) {
	switch rotate {
	case 90:
		return ry, RawWidth - 1 - rx, RawHeight, RawWidth
	case 180:
		return RawWidth - 1 - rx, RawHeight - 1 - ry, RawWidth, RawHeight
	case 270:
		return RawHeight - 1 - ry, rx, RawHeight, RawWidth
	default:
		return rx, ry, RawWidth, RawHeight
	}
}

// InverseTransform maps oriented coordinates back to raw panel coordinates.
func InverseTransform(x, y, rotate int) (rx, ry int) {
	switch rotate {
	case 90:
		return RawWidth - 1 - y, x
	case 180:
		return RawWidth - 1 - x, RawHeight - 1 - y
	case 270:
		return y, RawHeight - 1 - x
	default:
		return x, y
	}
}

func PhysicalButtons(rotate int) (primary, secondary uint16) {
	switch rotate {
	case 180:
		return KEY_PAGEDOWN, KEY_PAGEUP
	case 270:
		return KEY_PAGEDOWN, KEY_PAGEUP
	default:
		return KEY_PAGEUP, KEY_PAGEDOWN
	}
}
