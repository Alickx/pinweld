package app

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

func TestFixedPixelSelectionAcrossScales(t *testing.T) {
	left := testOverlay(400, 300)
	session := left.sess
	left.shot = solidShot(image.Rect(0, 0, 400, 300), 2, color.RGBA{R: 255, A: 255})
	right := newOverlay(session, *solidShot(image.Rect(400, 0, 800, 300), 1, color.RGBA{B: 255, A: 255}), image.Rect(400, 0, 800, 300))
	session.overlays = append(session.overlays, right)
	session.sel = box{X: 370, Y: 80, W: 70, H: 40}
	form := &dimensionForm{host: left, mode: dimensionSize, unit: dimensionPixel, width: "101", height: "57"}
	session.dimensions = form
	session.applyDimensions(form)
	if session.dimensions != nil || session.sel.W != 50.5 || session.sel.H != 28.5 {
		t.Fatalf("fixed selection: %+v (%s)", session.sel, form.err)
	}
	session.annots.add(annot{tool: toolLine, from: pt{X: 380, Y: 95}, to: pt{X: 415, Y: 95}, width: 2, color: ui.RGB(255, 255, 255)})
	img := session.renderJob().render()
	if img.Bounds().Size() != image.Pt(101, 57) || img.RGBAAt(59, 2).R != 255 || img.RGBAAt(60, 2).B != 255 {
		t.Fatalf("mixed output: %v, seam %v/%v", img.Bounds(), img.RGBAAt(59, 2), img.RGBAAt(60, 2))
	}
	session.nudge(ui.KeyRight, true, true)
	session.nudge(ui.KeyRight, true, true)
	session.nudge(ui.KeyRight, true, true)
	if width, height := session.pixelSize(); width != 101 || height != 57 || session.sel.X != 400 {
		t.Errorf("fixed sizing changed at display boundary: %+v, %d×%d", session.sel, width, height)
	}
}

func solidShot(bounds image.Rectangle, scale int, fill color.RGBA) *screen.Shot {
	pixels := image.NewRGBA(image.Rectangle{Max: bounds.Size().Mul(scale)})
	draw.Draw(pixels, pixels.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	return &screen.Shot{Display: screen.Display{Bounds: bounds, Scale: float64(scale)}, Image: pixels}
}

func TestDimensionsOverlayAcceptsAndCancels(t *testing.T) {
	overlay := testOverlay(800, 600)
	overlay.ready = true
	overlay.sel = box{X: 120, Y: 100, W: 220, H: 150}
	tester := ui.NewTester(overlay.view, 800, 600)
	tester.Key(ui.Alt, ui.KeyD)
	if overlay.sess.dimensions == nil {
		t.Fatal("D did not open dimensions")
	}
	if err := tester.Click(dimensionSize); err != nil {
		t.Fatal(err)
	}
	if form := overlay.sess.dimensions; form == nil || form.mode != dimensionSize {
		t.Fatalf("fixed size button did not change form mode: %+v", form)
	}
	if err := tester.Click("应用"); err != nil {
		t.Fatal(err)
	}
	if !overlay.sess.region.fixed() || overlay.sess.dimensions != nil || overlay.sel.W != 220 {
		t.Fatalf("size did not apply: %+v (form %+v)", overlay.sess.region, overlay.sess.dimensions)
	}
	tester.Key(ui.Alt, ui.KeyD)
	if overlay.sess.dimensions == nil {
		t.Fatal("dimensions lost keyboard focus after apply")
	}
	tester.Key(0, ui.KeyEscape)
	if overlay.sess.dimensions != nil || !overlay.hasSel {
		t.Fatal("Escape did not preserve the selection")
	}
}

func TestRatioStaysFixedAtBoundary(t *testing.T) {
	area := box{W: 400, H: 300}
	for _, centered := range []bool{false, true} {
		next := ratioDrag(pt{X: 350, Y: 100}, pt{X: 395, Y: 295}, area, 16.0/9.0, centered)
		if next != next.intersected(area) || abs(next.W/next.H-16.0/9.0) > 0.0001 {
			t.Errorf("ratio outside bounds: %+v", next)
		}
	}
}

func TestQuickJPGNoOverwriteAndLocalRegion(t *testing.T) {
	dir := t.TempDir()
	out := localOutput{dir: dir, format: "JPG", template: "local-{width}x{height}"}
	pixels := image.NewRGBA(image.Rect(0, 0, 9, 5))
	first, err := out.write(pixels, "截图", time.Time{}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := out.write(pixels, "截图", time.Time{}, true, nil)
	if err != nil || filepath.Base(first) != "local-9x5.jpg" || filepath.Base(second) != "local-9x5-2.jpg" {
		t.Fatalf("collision: %s %s, %v", first, second, err)
	}
	data, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil || decoded.Bounds() != pixels.Bounds() || color.RGBAModel.Convert(decoded.At(0, 0)).(color.RGBA).R != 255 {
		t.Fatalf("JPEG dimensions/white backdrop failed: %v", err)
	}
	for _, name := range []string{"../foo", "foo/bar", "bad{year}", "\x00", "..", "a*b", "a?b", `a"b`, "a<b", "a>b", "a|b", "trailing ", "trailing.", "CON", "nul", "COM1", "lpt9.txt"} {
		if validFilename(name) {
			t.Errorf("accepted invalid template %q", name)
		}
	}
	for _, name := range []string{"{kind}_{date}_{time}", "capture-1", "my.shot", "console"} {
		if !validFilename(name) {
			t.Errorf("rejected valid template %q", name)
		}
	}
	path := filepath.Join(dir, "last-region.json")
	instance := &app{lastRegionPath: path}
	instance.recordRegion(box{W: 20, H: 30})
	want := box{X: -55, Y: 80, W: 101.5, H: 70}
	instance.recordRegion(want)
	instance.historyJobs.Wait()
	restored := &app{}
	restored.loadRegion(path)
	if restored.lastRegion != want {
		t.Errorf("region restored %+v, want %+v", restored.lastRegion, want)
	}
}

func TestLinePolylineStyleReshapeAndDuplicate(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 65, Y: 65, W: 560, H: 410}
	overlay.width = 2
	tester := ui.NewTester(overlay.view, 900, 700)
	tester.Key(0, ui.KeyL)
	tester.Press(100, 125)
	tester.Release(200, 125)
	tester.Key(0, ui.KeyK)
	tester.ClickAt(155, 200)
	tester.ClickAt(200, 270)
	tester.Move(270, 240)
	tester.ClickAt(270, 240)
	tester.Key(0, ui.KeyEnter)
	if len(overlay.annots.list) != 2 || len(overlay.annots.list[1].points()) != 3 {
		t.Fatalf("line/polyline did not commit: %+v", overlay.annots.list)
	}
	tester.Key(0, ui.KeyEscape)
	tester.ClickAt(155, 125)
	if overlay.annots.selected() != 0 {
		t.Fatal("line was not hit at the midpoint")
	}
	overlay.act(tbItem{action: actColor, swatch: ui.RGB(40, 50, 60), enabled: true})
	overlay.act(tbItem{action: actOpacity, size: 50, enabled: true})
	overlay.act(tbItem{action: actWidth, width: 4, enabled: true})
	overlay.act(tbItem{action: actDash, enabled: true})
	tester.Press(200, 125)
	tester.Release(220, 150)
	mark := overlay.annots.list[0]
	if mark.to != (pt{X: 220, Y: 150}) || mark.width != 4 || !mark.dashed || mark.color.A != 128 || mark.color.R != 40 {
		t.Fatalf("style/shape edit was not applied: %+v", mark)
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyC)
	tester.Key(ui.Cmd|ui.Shift, ui.KeyV)
	if len(overlay.annots.list) != 3 {
		t.Fatal("copy/paste did not add a mark")
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	if len(overlay.annots.list) != 2 {
		t.Fatal("undo did not remove the pasted mark")
	}
	overlay.ptr = pt{X: 160, Y: 137.5}
	overlay.sess.press(overlay, ui.InputEvent{Mods: ui.Alt})
	overlay.ptr = pt{X: 185, Y: 175}
	overlay.sess.release(overlay)
	if len(overlay.annots.list) != 3 || overlay.annots.list[2].from == mark.from {
		t.Fatal("Option-drag did not duplicate the line")
	}
	overlay.useTool(toolRect)
	if overlay.color == mark.color {
		t.Fatal("color memory leaked to a different tool")
	}
	if overlay.width == mark.width {
		t.Fatal("width memory leaked to a different tool")
	}
	overlay.useTool(toolLine)
	if overlay.color != mark.color {
		t.Fatalf("line lost its color and opacity: %+v", overlay.color)
	}
	if overlay.width != mark.width {
		t.Fatalf("line lost its stroke width: got %v, want %v", overlay.width, mark.width)
	}
}

func TestGaussianAndPinPixels(t *testing.T) {
	impulse := image.NewRGBA(image.Rect(0, 0, 41, 41))
	draw.Draw(impulse, impulse.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	impulse.SetRGBA(20, 20, color.RGBA{R: 255, A: 255})
	blurred := gaussianBlur(impulse, 2)
	center, neighbor := blurred.RGBAAt(20, 20), blurred.RGBAAt(19, 20)
	if center.R >= 255 || center.R <= neighbor.R || neighbor.R == 0 || center.A != 255 || neighbor != blurred.RGBAAt(20, 21) {
		t.Errorf("Gaussian impulse shape: center %+v, neighbor %+v", center, neighbor)
	}
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	mark := color.RGBA{R: 45, G: 23, B: 11, A: 64}
	img.SetRGBA(0, 1, mark)
	turned := transformPin(img, pinClockwise, image.Rectangle{})
	if turned.Bounds().Size() != image.Pt(2, 3) || turned.RGBAAt(0, 0) != mark ||
		transformPin(turned, pinCounterclockwise, image.Rectangle{}).RGBAAt(0, 1) != mark ||
		transformPin(img, pinFlipX, image.Rectangle{}).RGBAAt(2, 1) != mark ||
		transformPin(img, pinFlipY, image.Rectangle{}).RGBAAt(0, 0) != mark {
		t.Fatal("rotation/mirror changed the wrong pixels")
	}
	region := pinCropPixels(box{Y: 0.5, W: 0.5, H: 0.5}, image.Pt(1, 1), img.Bounds().Size())
	cropped := transformPin(img, pinCropToRegion, region)
	if cropped.Bounds().Size() != image.Pt(2, 1) || cropped.RGBAAt(0, 0) != mark {
		t.Fatalf("crop at fractional zoom: %v", region)
	}
	filtered := filterPin(cropped, true, true).RGBAAt(0, 0)
	if filtered.A != mark.A || filtered.R != filtered.G || filtered.G != filtered.B || filtered.R != 37 {
		t.Errorf("gray/invert premultiplied color: %+v", filtered)
	}
	if got := renderPinText("#FA8120", 2).RGBAAt(40, 40); got != (color.RGBA{R: 250, G: 129, B: 32, A: 255}) {
		t.Errorf("color pin sampled %+v", got)
	}
}

func TestBlurAndDashedExport(t *testing.T) {
	overlay := testOverlay(300, 200)
	overlay.shot = solidShot(image.Rect(0, 0, 300, 200), 1, color.RGBA{A: 255})
	for y := 0; y < 200; y++ {
		for x := 0; x < 300; x += 2 {
			overlay.shot.Image.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	overlay.sel = box{X: 15, Y: 15, W: 250, H: 160}
	overlay.tool, overlay.width = toolBlur, 2
	overlay.ptr = pt{X: 60, Y: 60}
	overlay.sess.press(overlay, ui.InputEvent{})
	overlay.ptr = pt{X: 185, Y: 120}
	overlay.sess.release(overlay)
	if len(overlay.annots.list) != 1 || overlay.annots.list[0].mosaic().bitmap == nil {
		t.Fatal("blur region was not baked")
	}
	overlay.annots.add(annot{tool: toolLine, width: 2, dashed: true, color: ui.RGB(0, 255, 0),
		from: pt{X: 25, Y: 35}, to: pt{X: 125, Y: 35}})
	output := overlay.sess.renderJob().render()
	if inside, outside := output.RGBAAt(75, 75), output.RGBAAt(35, 75); inside.R < 90 || inside.R > 170 || outside.R != 255 {
		t.Errorf("blur was not confined to the annotation: inside %v, outside %v", inside, outside)
	}
	if stroke, gap := output.RGBAAt(12, 20), output.RGBAAt(18, 20); stroke.G < 128 || gap.G != 0 {
		t.Errorf("dashed line has no pixel gap: stroke %v, gap %v", stroke, gap)
	}
}
