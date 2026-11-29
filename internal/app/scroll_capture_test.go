package app

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

func TestScrollFrameCopiesNativePixelsAtFractionalEdges(t *testing.T) {
	shot := screen.Shot{
		Display: screen.Display{Bounds: image.Rect(-100, 30, 0, 130), Scale: 2},
		Image:   scrollTestPattern(200, 200),
	}
	frame := cropScrollFrame(shot, box{X: -90.2, Y: 49.8, W: 50.3, H: 50.3})
	if frame.Rect != image.Rect(0, 0, 100, 100) {
		t.Fatalf("crop bounds %v, want 100 × 100 native pixels", frame.Rect)
	}
	for y := range 100 {
		for x := range 100 {
			if got, want := frame.RGBAAt(x, y), shot.Image.RGBAAt(x+20, y+40); got != want {
				t.Fatalf("crop at (%d,%d) = %v, want %v", x, y, got, want)
			}
		}
	}
}

func scrollTestPattern(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			img.SetRGBA(x, y, color.RGBA{R: byte(x), G: byte(y), B: byte((x + y) % 2 * 255), A: 255})
		}
	}
	return img
}

func TestFinishedScrollPreviewReadsOriginalPixels(t *testing.T) {
	img := scrollTestPattern(820, 1600)
	sc := &scrollCapture{app: &app{}, result: img, preview: ui.NewBitmap(img), size: img.Rect.Size(), scale: 2, count: 3}
	tt := ui.NewTester(sc.view, 386, 340)
	tt.SetScale(2)
	r, ok := tt.Find("长截图原图")
	if !ok {
		t.Fatal("finished capture did not open at original size")
	}
	at := image.Pt(int(round(r.X*2))+40, int(round(r.Y*2))+40)
	check := func(x, y int) {
		t.Helper()
		view := tt.Image()
		for dx := range 16 {
			if got, want := view.RGBAAt(at.X+dx, at.Y), img.RGBAAt(x+dx, y); got != want {
				t.Fatalf("preview at %v (+%d) = %v, want source (%d, %d) = %v", at, dx, got, x+dx, y, want)
			}
		}
	}
	check(40, 40)
	tt.Scroll(float32(at.X)/2, float32(at.Y)/2, 10, 20)
	check(60, 80)
	if err := tt.Click("全图"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("长截图全图"); !ok {
		t.Fatal("overview unavailable")
	}
	if err := tt.Click("原始大小"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("长截图原图"); !ok {
		t.Fatal("original size unavailable after showing overview")
	}
}
