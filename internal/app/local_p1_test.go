package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

func testSolid(width, height int, value color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(value), image.Point{}, draw.Src)
	return img
}

func TestEditableProjectRestoresExactPixelsAndEffects(t *testing.T) {
	base := testSolid(215, 161, color.NRGBA{R: 40, G: 90, B: 140, A: 255})
	effect := testSolid(12, 18, color.NRGBA{R: 71, G: 115, B: 74, A: 206})
	job := &renderJob{sel: box{X: -431.5, Y: 128, W: 107.5, H: 80.5}, scale: 2, base: base, rounded: true}
	arrow := annot{tool: toolArrow, from: pt{-421.5, 141}, to: pt{-354, 158}, width: 3, dashed: true, rot: 12, color: ui.RGBA(240, 160, 20, .6)}
	for index, kind := range []tool{toolRect, toolText, toolNumber, toolPen, toolMosaic, toolBlur, toolLens} {
		mark := annot{tool: kind, from: pt{-424 + float32(index)*8, 159}, to: pt{-399 + float32(index)*8, 184}, width: 3, color: ui.RGB(245, 80, 25)}
		switch kind {
		case toolRect:
			mark.data = cornerRadius(5)
		case toolText:
			mark.data = textMark{value: "测试 OCR", size: 14}
		case toolNumber:
			mark.data = badgeNumber(7)
		case toolPen:
			mark.data = strokePoints{mark.from, mark.to}
		case toolMosaic:
			mark.data = (mosaicMark{block: 8, points: strokePoints{mark.from, mark.to}}).withPixels(effect, true)
		case toolBlur, toolLens:
			mark.data = (mosaicMark{block: 6}).withPixels(effect, kind != toolBlur)
		}
		job.annots = append(job.annots, mark)
	}
	job.annots = append(job.annots, arrow)
	flat, project := job.output(false)
	data, err := project.encode()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := decodeProject(data)
	if err != nil {
		t.Fatal(err)
	}
	if restored.size != (box{W: 107.5, H: 80.5}) || restored.scale != 2 || restored.radius != 16 || len(restored.marks) != len(job.annots) {
		t.Fatalf("project metadata differs: %+v", restored)
	}
	if got := restored.marks[len(restored.marks)-1]; got.from != (pt{10, 13}) || !got.dashed || got.rot != arrow.rot || got.color != arrow.color {
		t.Fatalf("arrow payload changed: %+v", got)
	}
	if !bytes.Equal(base.Pix, restored.base.Pix) || !bytes.Equal(flat.Pix, restored.render().Pix) {
		t.Fatal("flattened or original pixels changed on reopening")
	}
	restored.marks = nil
	if bytes.Equal(flat.Pix, restored.render().Pix) || restored.render().RGBAAt(0, 0).A != 0 {
		t.Fatal("removing annotations must expose the original, clipped base")
	}
}

func TestLocalWorkbenchCompositionAndDrop(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	green := color.NRGBA{G: 255, A: 255}
	first := image.NewRGBA(image.Rect(0, 0, 26, 15))
	draw.Draw(first, image.Rect(3, 1, 23, 11), image.NewUniform(red), image.Point{}, draw.Src)
	second := testSolid(10, 8, blue)
	data, err := encodePNG(second)
	if err != nil {
		t.Fatal(err)
	}
	images, err := readImageDrop(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))), 1, 80)
	if err != nil || len(images) != 1 || !bytes.Equal(images[0].Pix, second.Pix) {
		t.Fatalf("drop failed: %v", err)
	}
	out, err := buildCanvas([]*image.RGBA{first, images[0]}, canvasOptions{padding: 4, radius: 3, ratio: image.Pt(1, 1), balance: true,
		background: green, horizontal: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Bounds().Size() != image.Pt(40, 40) || out.RGBAAt(12, 20) != red || out.RGBAAt(31, 20) != blue || out.RGBAAt(0, 0).G != 255 {
		t.Fatal("canvas dimensions, centering, or import order changed")
	}
	withShadow, err := buildCanvas([]*image.RGBA{second}, canvasOptions{shadow: true, balance: true, radius: 3})
	if err != nil || withShadow.RGBAAt(26, 33).A == 0 || withShadow.RGBAAt(0, 0).A != 0 {
		t.Fatal("shadow should fade outside an opaque image without replacing the transparent background")
	}
	widescreen, err := buildCanvas([]*image.RGBA{first}, canvasOptions{ratio: image.Pt(16, 9)})
	if err != nil || widescreen.Bounds().Size() != image.Pt(32, 18) {
		t.Fatal("16:9 output must use an exact pixel aspect ratio")
	}
}

func TestFullDisplaySelectionAndPickedColorFormats(t *testing.T) {
	s := &session{app: &app{}}
	frozen := screen.Shot{Display: screen.Display{Bounds: image.Rect(-400, -100, 500, 600), Scale: 1}, Image: testSolid(900, 700, color.White)}
	o := newOverlay(s, frozen, image.Rect(-400, -55, 500, 554))
	s.overlays = []*overlay{o}
	if !s.captureKey(o, ui.InputEvent{Key: ui.Key3}) || !s.fullDisplay || s.sel != (box{X: -400, Y: -100, W: 900, H: 700}) {
		t.Fatalf("full display omitted menu-bar or dock pixels: %+v", s.sel)
	}
	if !s.captureKey(o, ui.InputEvent{Key: ui.Key2}) || s.hasSel || !s.windowOnly {
		t.Fatal("failed to switch from display to window mode")
	}
	value := ui.RGB(255, 0, 128)
	for format, want := range map[string]string{"HEX": "#FF0080", "RGB": "rgb(255, 0, 128)", "HSL": "hsl(330, 100%, 50%)"} {
		if got := colorCode(value, format); got != want {
			t.Errorf("%s: got %q, want %q", format, got, want)
		}
	}
}
