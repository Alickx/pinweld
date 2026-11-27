package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPinHoverOutline(t *testing.T) {
	const width, height, radius = 100, 70, 16
	photo := image.NewRGBA(image.Rect(0, 0, 1, 1))
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	photo.SetRGBA(0, 0, white)
	pinned := &pin{bmp: ui.NewBitmap(photo), hover: true}
	frame := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(paint *ui.Painter, bounds ui.Rect) {
			paint.Clip(bounds, radius, func() { pinned.paint(paint, bounds, radius) })
		})
	}, width, height, 1)
	blue := func(pixel color.RGBA) bool { return pixel.B > 180 && int(pixel.B)-int(pixel.R) > 80 }
	for _, point := range []image.Point{{X: width / 2, Y: 0}, {X: 0, Y: height / 2}} {
		if pixel := frame.RGBAAt(point.X, point.Y); !blue(pixel) {
			t.Errorf("no highlight on the straight edge at %v: %v", point, pixel)
		}
	}
	arc := false
	for offset := 2; offset < radius; offset++ {
		if blue(frame.RGBAAt(offset, offset)) {
			arc = true
			break
		}
	}
	if !arc {
		t.Error("highlight is cut off at the rounded corner")
	}
	if pixel := frame.RGBAAt(width/2, height/2); pixel != white {
		t.Errorf("highlight changed the image center: %v", pixel)
	}
}

func TestPinContextMenuTogglesHighlight(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 1, 1))
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	photo.SetRGBA(0, 0, white)
	pinned := &pin{bmp: ui.NewBitmap(photo)}
	tester := ui.NewTester(pinned.view, 100, 70)
	tester.Move(50, 35)
	if got := tester.Image().RGBAAt(50, 0); got == white {
		t.Fatal("no highlight initially")
	}
	for _, hidden := range []bool{true, false} {
		tester.RightClickAt(50, 35)
		if err := tester.ChooseMenuItem("显示高亮边框"); err != nil {
			t.Fatal(err)
		}
		tester.Move(60, 35)
		if got := tester.Image().RGBAAt(50, 0); (got == white) != hidden {
			t.Fatalf("hide = %v but edge pixel is %v", hidden, got)
		}
	}
}
