package main

import "testing"

func TestOrientationCorners(t *testing.T) {
	cases := []struct{ r, rx, ry, x, y, w, h int }{{0, 0, 0, 0, 0, 1264, 1680}, {0, 1263, 1679, 1263, 1679, 1264, 1680}, {90, 0, 0, 0, 1263, 1680, 1264}, {90, 1263, 1679, 1679, 0, 1680, 1264}, {180, 0, 0, 1263, 1679, 1264, 1680}, {180, 1263, 1679, 0, 0, 1264, 1680}, {270, 0, 0, 1679, 0, 1680, 1264}, {270, 1263, 1679, 0, 1263, 1680, 1264}}
	for _, c := range cases {
		x, y, w, h := Transform(c.rx, c.ry, c.r)
		if x != c.x || y != c.y || w != c.w || h != c.h {
			t.Errorf("rotate %d got %d,%d,%d,%d", c.r, x, y, w, h)
		}
	}
}
func TestInverseTransform(t *testing.T) {
	for _, rot := range []int{0, 90, 180, 270} {
		for _, p := range []struct{ x, y int }{{0, 0}, {17, 31}, {RawWidth - 1, RawHeight - 1}} {
			x, y, _, _ := Transform(p.x, p.y, rot)
			rx, ry := InverseTransform(x, y, rot)
			if rx != p.x || ry != p.y {
				t.Fatalf("rot=%d raw=(%d,%d) got=(%d,%d)", rot, p.x, p.y, rx, ry)
			}
		}
	}
}
func TestPhysicalButtons(t *testing.T) {
	for _, c := range []struct{ r, p, s int }{{0, 104, 109}, {90, 104, 109}, {180, 109, 104}, {270, 109, 104}} {
		p, s := PhysicalButtons(c.r)
		if int(p) != c.p || int(s) != c.s {
			t.Errorf("rotate %d got %d/%d", c.r, p, s)
		}
	}
}
