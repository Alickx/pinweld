package app

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"image/draw"
	"io"
	"testing"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/ax"
	"pinweld/internal/ocr"
	"pinweld/internal/screen"
)

func TestActiveWindowUsesFrontAppZOrder(t *testing.T) {
	frame := image.Rect(50, 60, 600, 400)
	list := []screen.Window{
		{ID: 1, PID: 9, Bounds: frame, Alpha: 1},
		{ID: 2, PID: 8, Bounds: frame, Alpha: 1, Layer: 20},
		{ID: 3, PID: 8, Bounds: frame, Alpha: 0},
		{ID: 4, PID: 8, Bounds: frame, Alpha: 1},
		{ID: 5, PID: 8, Bounds: image.Rect(60, 65, 80, 90), Alpha: 1},
	}
	if got, ok := activeWindow(list, 8); !ok || got.ID != 4 {
		t.Fatalf("active window = %+v (%t)", got, ok)
	}
	for _, pid := range []int{0, 10} {
		if got, ok := activeWindow(list, pid); ok {
			t.Fatalf("cannot substitute another app for PID %d: %+v", pid, got)
		}
	}
}

func TestControlHierarchyStepsBothDirections(t *testing.T) {
	o := testOverlay(800, 600)
	s := o.sess
	o.hasSel = false
	query := &controlQuery{point: image.Pt(140, 140), frame: box{X: 30, Y: 50, W: 600, H: 400}, hierarchy: true}
	o.control = query
	o.sess.finishControl(o, nil, query, []ax.Element{
		{Role: "AXButton", Bounds: image.Rect(120, 125, 180, 155)},
		{Role: "AXGroup", Bounds: image.Rect(120, 125, 180, 155)},
		{Role: "AXGroup", Bounds: image.Rect(130, 125, 160, 170)},
		{Role: "AXGroup", Bounds: image.Rect(100, 104, 200, 180)},
		{Role: "AXWindow", Bounds: image.Rect(30, 50, 630, 450)},
	})
	if len(query.levels) != 3 || query.bounds != (box{X: 120, Y: 125, W: 60, H: 30}) {
		t.Fatalf("invalid hierarchy: %+v", query.levels)
	}
	s.key(o, ui.InputEvent{Key: ui.KeyUp, Mods: ui.Alt})
	if query.level != 1 || query.bounds != (box{X: 100, Y: 104, W: 100, H: 76}) {
		t.Fatalf("hover parent = %+v", query.bounds)
	}
	o.hasHover, o.hover = true, query.frame
	s.pickHovered(o)
	s.key(o, ui.InputEvent{Key: ui.KeyUp, Mods: ui.Alt})
	if s.sel != query.frame {
		t.Fatalf("root selection = %+v", s.sel)
	}
	s.key(o, ui.InputEvent{Key: ui.KeyDown, Mods: ui.Alt})
	s.key(o, ui.InputEvent{Key: ui.KeyDown, Mods: ui.Alt})
	if query.level != 0 || s.sel != query.levels[0].bounds {
		t.Fatalf("child selection = %+v", s.sel)
	}
}

func TestWASDCursorUsesBackingPixelsWithoutMovingRegion(t *testing.T) {
	o := testOverlay(400, 300)
	o.shot = solidShot(image.Rect(-400, 0, 0, 300), 2, color.RGBA{A: 255})
	s := o.sess
	o.ptr, o.ptrKnown = pt{X: 120, Y: 90}, true
	s.sel = box{X: -310, Y: 90, W: 60, H: 50}
	initial := s.sel
	var warped pt
	warp := func(x, y float64) bool { warped = pt{X: float32(x), Y: float32(y)}; return true }
	s.nudgeCursor(o, ui.KeyD, warp)
	s.nudgeCursor(o, ui.KeyW, warp)
	if warped != (pt{X: -279.5, Y: 89.5}) || o.cursorPixel() != image.Pt(241, 179) || s.sel != initial {
		t.Fatalf("cursor=%+v; pixel=%v; region=%+v", warped, o.cursorPixel(), s.sel)
	}
	o.hasSel, s.snap = false, true
	s.press(o, ui.InputEvent{})
	s.nudgeCursor(o, ui.KeyD, warp)
	s.nudgeCursor(o, ui.KeyS, warp)
	s.release(o)
	if !s.hasSel || s.sel.W != 0.5 || s.sel.H != 0.5 {
		t.Fatalf("drag must retain the one-pixel selection: %+v", s.sel)
	}
}

func TestWhiteboardFormatAlphaAndPDFStream(t *testing.T) {
	white := blankProject(7, 5, false)
	board := blankProject(7, 5, true)
	if !white.base.Opaque() || board.base.Opaque() {
		t.Fatal("white and transparent modes must use different pixels")
	}
	board.base.SetRGBA(6, 4, color.RGBA{R: 128, A: 128})
	for _, format := range outputFormats {
		data, ext, err := encodeOutput(board.base, format)
		if err != nil {
			t.Fatal(err)
		}
		if ext == "pdf" {
			objects := bytes.SplitN(data, []byte("stream\n"), 2)
			if len(objects) != 2 || !bytes.Contains(objects[0], []byte("/MediaBox [0 0 841.89 595.28]")) {
				t.Fatalf("invalid landscape PDF header: %q", objects[0])
			}
			reader, err := zlib.NewReader(bytes.NewReader(objects[1]))
			if err != nil {
				t.Fatal(err)
			}
			pixels, err := io.ReadAll(reader)
			reader.Close()
			if err != nil || len(pixels) != 7*5*3 || !bytes.Equal(pixels[:3], []byte{255, 255, 255}) || !bytes.Equal(pixels[len(pixels)-3:], []byte{255, 127, 127}) {
				t.Fatalf("incorrect PDF image bytes: %v (%v)", pixels, err)
			}
			continue
		}
		decoded, actual, err := image.Decode(bytes.NewReader(data))
		if err != nil || decoded.Bounds() != board.base.Bounds() {
			t.Fatalf("%s decode: %s, %v", format, actual, err)
		}
		_, _, _, alpha := decoded.At(0, 0).RGBA()
		if (alpha == 0) != (ext == "png" || ext == "tiff") {
			t.Errorf("%s transparency = %d", format, alpha)
		}
	}
	if got, ok := outputFormat(".TiF"); !ok || got != "TIFF" {
		t.Fatalf("extension alias = %q (%t)", got, ok)
	}
}

func TestStickerAndWatermarkProjectRoundTrip(t *testing.T) {
	board := blankProject(120, 100, true)
	board.marks = []annot{
		{tool: toolSticker, data: stickerID(2), from: pt{X: 15, Y: 15}, to: pt{X: 42, Y: 50}, color: ui.RGB(29, 120, 200), rot: 12},
		{tool: toolWatermark, from: pt{X: 30, Y: 60}, to: pt{X: 30, Y: 60}, color: ui.RGBA(0, 0, 0, 0.5), data: textMark{value: "Private", size: 18}},
	}
	data, err := board.encode()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := decodeProject(data)
	if err != nil || reopened.marks[0].sticker() != 2 || reopened.marks[1].text().value != "Private" {
		t.Fatalf("project recovery: %+v, %v", reopened, err)
	}
	before, after := board.render(), reopened.render()
	if !bytes.Equal(before.Pix, after.Pix) || bytes.Equal(after.Pix, board.base.Pix) || after.RGBAAt(0, 0).A != 0 {
		t.Fatal("transparent render diverged after recovery, or marks were not drawn")
	}
}

func TestSmartRepairRebuildsBackgroundAndRedactionFlattens(t *testing.T) {
	frame := image.Rect(0, 0, 110, 70)
	bg := color.RGBA{R: 233, G: 210, B: 193, A: 255}
	base := solidShot(frame, 2, bg).Image
	selection := box{X: -30, Y: 13, W: 110, H: 70}
	detection := ocr.Region{X: .2, Y: .2, Width: .4, Height: .2, Text: "test@example.com"}
	found := ocr.Result{Regions: []ocr.Region{detection, {Text: "normal text"}}, Faces: []ocr.Region{{X: .8, Y: .6, Width: .1, Height: .2}}, CodeRegions: []ocr.Region{{X: .1, Y: .5, Width: .2, Height: .3}}}
	native := regionBox(detection, selection)
	marked := pixelRegion(native, selection, base.Rect)
	draw.Draw(base, marked, image.Black, image.Point{}, draw.Src)
	target := annot{from: native.center(), to: native.center()}
	marks := repairMarks(base, selection, repairRegions(found, selection, target))
	if len(marks) != 1 || marks[0].mosaic().pixels.RGBAAt(1, 1) != bg {
		t.Fatalf("repair did not reconstruct the opaque background: %v", marks)
	}
	job := &renderJob{sel: selection, base: base, scale: 2, annots: marks}
	center := marked.Min.Add(image.Pt(marked.Dx()/2, marked.Dy()/2))
	if repaired := job.render(); repaired.RGBAAt(center.X, center.Y) != bg || base.RGBAAt(center.X, center.Y) == bg {
		t.Fatal("repaired render should replace, not mutate, source pixels")
	}
	found.Regions = []ocr.Region{detection}
	redactions := defaultPrivacyPrefs().redactRegions(found, selection)
	if len(redactions) != 3 {
		t.Fatalf("expected private text, face and barcode bounds, got %v", redactions)
	}
	zone := redactions[0]
	job.annots = append(job.annots, annot{tool: toolRedact, from: pt{X: zone.X, Y: zone.Y}, to: pt{X: zone.maxX(), Y: zone.maxY()}})
	img, project := job.output(false)
	data, err := project.encode()
	if img.RGBAAt(center.X, center.Y) != (color.RGBA{A: 255}) || project.base != img || len(data) != 0 || err != nil || len(project.marks) != 0 {
		t.Fatalf("privacy output must contain only the irreversibly masked raster: %v", err)
	}
}

func TestSensitiveTextRecognitionRules(t *testing.T) {
	for _, line := range []string{"联系 138 0013 8000", "mail: Ａ＠ｅｘａｍｐｌｅ．ｏｒｇ", "电话 +44 7700 900012", "证件 11010519491231002X", "4111-1111-1111-1111"} {
		if len(defaultPrivacyPrefs().sensitiveRanges(line)) == 0 {
			t.Errorf("not classified: %q", line)
		}
	}
	for _, line := range []string{"版本 1.18.0", "日期 2026-11-27", "尺寸 1280 × 720"} {
		if len(defaultPrivacyPrefs().sensitiveRanges(line)) > 0 {
			t.Errorf("unlikely private: %q", line)
		}
	}
}

// card returns a card number that carries a valid check digit, built from a
// prefix so the test does not hold a real one.
func card(prefix string) string {
	digits := prefix + "0"
	for check := byte('0'); check <= '9'; check++ {
		digits = prefix + string(check)
		if luhnValid(digits) {
			return digits
		}
	}
	return digits
}

// TestSensitiveTextGrouping covers the same numbers written the ways the
// system reads them: the gaps between the groups of one picture are not the
// gaps of another, so the groups alone must not decide.
func TestSensitiveTextGrouping(t *testing.T) {
	eight := "88888888"
	tight := "138" + eight
	valid := card("4" + "11111111111111")
	for _, line := range []string{
		"手机：" + tight,
		"手机：" + tight[:3] + " " + tight[3:7] + " " + tight[7:],
		"手机：" + tight[:3] + "." + tight[3:7] + "." + tight[7:],
		"手机：" + tight[:3] + "  " + tight[3:7] + "  " + tight[7:],
		"手机：" + tight[:3] + "\u3000" + tight[3:7] + "\u3000" + tight[7:],
		"手机：" + "+86 " + tight[:3] + " " + tight[3:7] + " " + tight[7:],
		"客服：(010) " + eight[:4] + " " + eight[4:],
		"卡号：" + valid[:4] + " " + valid[4:8] + " " + valid[8:12] + " " + valid[12:],
		"卡号：" + valid,
		"证件：110105 19491231 002X",
		"证件：110105-19491231-002x",
		"证件：110101 19900307 0011",
	} {
		if len(defaultPrivacyPrefs().sensitiveRanges(line)) == 0 {
			t.Errorf("not classified: %q", line)
		}
	}
	for _, line := range []string{
		"版本 1.18.0 · 构建 20241127",
		"日期 2026-11-27 时间 14:35",
		"日期 2026-11-27 14.35",
		"日期 05/12/2026 12",
		"地址 192.168.100.123",
		"尺寸 1280 × 720",
		"订单号 " + "1" + "1111111111111",
		"编号 " + "9" + "8888" + " " + "8888",
		"REF" + tight + "A",
		"010    2026    1127",
		"编号 110105 19491231 001X",
	} {
		if len(defaultPrivacyPrefs().sensitiveRanges(line)) > 0 {
			t.Errorf("unlikely private: %q", line)
		}
	}
}
