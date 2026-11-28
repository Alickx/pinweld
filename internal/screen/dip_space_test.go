package screen

import (
	"image"
	"image/color"
	"testing"
)

func TestDIPSpaceSingleMonitorHighDPI(t *testing.T) {
	// 3840x2160 @ 200% (192 DPI) -> 1920x1080 DIPs
	s := newDIPSpace([]dipMonitor{
		{id: 1, bounds: image.Rect(0, 0, 3840, 2160), dpi: 192, primary: true},
	}, 96)

	if got, want := s.displayDIP(0), image.Rect(0, 0, 1920, 1080); got != want {
		t.Fatalf("displayDIP = %v, want %v", got, want)
	}
	if got, want := s.rectToDIP(image.Rect(200, 100, 1200, 700)), image.Rect(100, 50, 600, 350); got != want {
		t.Fatalf("rectToDIP = %v, want %v", got, want)
	}
	if got, want := s.pointToPixels(960, 540), image.Pt(1920, 1080); got != want {
		t.Fatalf("pointToPixels = %v, want %v", got, want)
	}
}

func TestDIPSpaceMultiMonitorMixedDPI(t *testing.T) {
	// Primary 2560x1440 @ 150% (144 DPI) and secondary to the right 1920x1080 @ 100% (96 DPI).
	// minDPI = 96, so origins are scaled by 96/96 = 1:
	//   primary origin = (0,0), DIP size = 1707x960
	//   secondary origin = (2560,0), DIP size = 1920x1080
	s := newDIPSpace([]dipMonitor{
		{id: 1, bounds: image.Rect(0, 0, 2560, 1440), dpi: 144, primary: true},
		{id: 2, bounds: image.Rect(2560, 0, 4480, 1080), dpi: 96, primary: false},
	}, 96)

	if got, want := s.displayDIP(0), image.Rect(0, 0, 1707, 960); got != want {
		t.Fatalf("primary displayDIP = %v, want %v", got, want)
	}
	if got, want := s.displayDIP(1), image.Rect(2560, 0, 4480, 1080); got != want {
		t.Fatalf("secondary displayDIP = %v, want %v", got, want)
	}
	// Window on secondary monitor at physical (2660, 100)-(3060, 400) maps 1:1 in DIPs.
	if got, want := s.rectToDIP(image.Rect(2660, 100, 3060, 400)), image.Rect(2660, 100, 3060, 400); got != want {
		t.Fatalf("secondary rectToDIP = %v, want %v", got, want)
	}
	// Cursor warp onto secondary monitor DIP (2660, 100) maps back to physical (2660, 100).
	if got, want := s.pointToPixels(2660, 100), image.Pt(2660, 100); got != want {
		t.Fatalf("secondary pointToPixels = %v, want %v", got, want)
	}
}

func TestBGRAToRGBA(t *testing.T) {
	// 2x1 pixels: BGRX = (0x33, 0x22, 0x11, 0x00), (0xAA, 0xBB, 0xCC, 0x00)
	buf := []byte{0x33, 0x22, 0x11, 0x00, 0xAA, 0xBB, 0xCC, 0x00}
	img := bgraToRGBA(buf, 2, 1)
	if got, want := img.RGBAAt(0, 0), (color.RGBA{R: 0x11, G: 0x22, B: 0x33, A: 0xFF}); got != want {
		t.Fatalf("pixel(0,0) = %+v, want %+v", got, want)
	}
	if got, want := img.RGBAAt(1, 0), (color.RGBA{R: 0xCC, G: 0xBB, B: 0xAA, A: 0xFF}); got != want {
		t.Fatalf("pixel(1,0) = %+v, want %+v", got, want)
	}
}
