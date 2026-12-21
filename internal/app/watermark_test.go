package app

import (
	"bytes"
	"image"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func findToolbarItem(tb toolbarLayout, action tbAction) (tbItem, bool) {
	for _, it := range tb.items {
		if it.action == action {
			return it, true
		}
	}
	return tbItem{}, false
}

func findToolbarTool(tb toolbarLayout, kind tool) (tbItem, bool) {
	for _, it := range tb.items {
		if it.action == actTool && it.tool == kind {
			return it, true
		}
	}
	return tbItem{}, false
}

func TestWatermarkLifecycleToggleAndToolSwitch(t *testing.T) {
	dir := t.TempDir()
	regionPath := filepath.Join(dir, "last-region.json")
	a := &app{lastRegionPath: regionPath}
	t.Cleanup(a.historyJobs.Wait)
	a.annotStyles[toolWatermark] = toolStyleMemory{FontSize: 26, WatermarkText: "内部资料"}
	a.annotColors[toolWatermark] = ui.Color{R: 10, G: 132, B: 255, A: percentToAlpha(35)}

	o := testOverlay(960, 720)
	o.sess.app = a
	o.sess.editor = a.newEditor()
	o.editor = &o.sess.editor
	o.ready = true
	o.hasSel = true
	o.sel = box{X: 80, Y: 80, W: 560, H: 360}

	if o.watermarkOn || o.activeWatermark() != nil {
		t.Fatal("fresh capture must start with watermark disabled")
	}

	tester := ui.NewTester(o.view, 960, 720)

	// Press Y shortcut to activate watermark: should enable with remembered text/color/size.
	tester.Key(0, ui.KeyY)
	if o.tool != toolWatermark || !o.watermarkOn {
		t.Fatalf("Y did not activate watermark: tool=%v on=%t", o.tool, o.watermarkOn)
	}
	wm := o.activeWatermark()
	if wm == nil || wm.Text != "内部资料" || wm.Size != 26 || alphaToPercent(wm.Color.A) != 35 {
		t.Fatalf("unexpected remembered watermark: %+v", wm)
	}
	if _, ok := findToolbarItem(o.tb, actWatermarkText); !ok {
		t.Fatal("watermark inline text slot missing from toolbar")
	}
	toggleItem, ok := findToolbarItem(o.tb, actWatermarkToggle)
	if !ok || !toggleItem.active {
		t.Fatalf("watermark toggle button missing or inactive: %+v, ok=%t", toggleItem, ok)
	}
	tester.Move(200, 200)
	if o.cursor() != ui.CursorDefault {
		t.Fatalf("cursor on watermark tool = %v, want CursorDefault", o.cursor())
	}

	// Clicking inside the selection must NOT spawn the legacy single-point text editor.
	tester.ClickAt(200, 200)
	if o.text != nil || o.mode != modeIdle {
		t.Fatalf("canvas click under toolWatermark opened legacy text editor: text=%v mode=%v", o.text, o.mode)
	}

	// Switching to another tool keeps the watermark active and keeps tbiWatermark reachable on the main bar.
	tester.Key(0, ui.KeyR)
	if o.tool != toolRect {
		t.Fatalf("failed to switch to toolRect: got %v", o.tool)
	}
	if !o.watermarkOn || o.activeWatermark() == nil {
		t.Fatal("switching tools unexpectedly disabled watermark")
	}
	if _, ok := findToolbarTool(o.tb, toolWatermark); !ok {
		t.Fatal("active watermark button should remain forced on the main toolbar after switching tools")
	}

	// Re-selecting watermark and clicking toggle disables watermark while preserving text.
	tester.Key(0, ui.KeyY)
	toggleItem, ok = findToolbarItem(o.tb, actWatermarkToggle)
	if !ok {
		t.Fatal("toggle button not found after returning to watermark tool")
	}
	tc := toggleItem.b.center()
	tester.ClickAt(tc.X, tc.Y)
	if o.watermarkOn || o.activeWatermark() != nil {
		t.Fatal("toggle click did not disable watermark")
	}
	if o.watermark.Text != "内部资料" {
		t.Fatalf("disabling watermark erased text: got %q", o.watermark.Text)
	}
	if a.rememberedWatermark().Text != "内部资料" {
		t.Fatalf("disabling watermark erased remembered text: got %q", a.rememberedWatermark().Text)
	}
}

func TestWatermarkInlineInputFocusAndShortcutIsolation(t *testing.T) {
	dir := t.TempDir()
	regionPath := filepath.Join(dir, "last-region.json")
	a := &app{lastRegionPath: regionPath}
	t.Cleanup(a.historyJobs.Wait)

	o := testOverlay(960, 720)
	o.sess.app = a
	o.sess.editor = a.newEditor()
	o.editor = &o.sess.editor
	o.ready = true
	o.hasSel = true
	o.sel = box{X: 80, Y: 80, W: 560, H: 360}
	tester := ui.NewTester(o.view, 960, 720)

	// First use with empty remembered text: activating watermark auto-focuses the inline input.
	tester.Key(0, ui.KeyY)
	if !o.wmInputFocused {
		t.Fatal("expected inline watermark input to auto-focus when text is empty")
	}

	// Typing letters that match canvas shortcuts (A, T, Y, R) must go into the watermark text, not switch tools.
	tester.Type("ATYR123")
	if o.tool != toolWatermark {
		t.Fatalf("typing inside watermark input switched tool to %v", o.tool)
	}
	if o.watermark.Text != "ATYR123" {
		t.Fatalf("watermark text = %q, want %q", o.watermark.Text, "ATYR123")
	}
	if wm := o.activeWatermark(); wm == nil || wm.Text != "ATYR123" {
		t.Fatalf("active watermark did not update live: %+v", wm)
	}

	// Pressing Escape blurs the input back to canvas without closing capture or turning off watermark.
	tester.Key(0, ui.KeyEscape)
	if o.wmInputFocused {
		t.Fatal("Escape did not blur watermark input")
	}
	if !o.hasSel || !o.watermarkOn || o.watermark.Text != "ATYR123" {
		t.Fatalf("Escape disturbed capture/watermark state: hasSel=%t on=%t text=%q", o.hasSel, o.watermarkOn, o.watermark.Text)
	}

	// Clicking the inline input again focuses it, pressing Enter commits & blurs without copying,
	// and subsequent canvas shortcut R works normally.
	slot, ok := findToolbarItem(o.tb, actWatermarkText)
	if !ok {
		t.Fatal("watermark input slot missing")
	}
	sc := slot.b.center()
	tester.ClickAt(sc.X, sc.Y)
	if !o.wmInputFocused {
		t.Fatal("clicking watermark input did not focus it")
	}
	tester.Key(0, ui.KeyEnter)
	if o.wmInputFocused {
		t.Fatal("Enter did not blur watermark input")
	}
	if !o.hasSel || !o.watermarkOn {
		t.Fatal("Enter inside watermark input unexpectedly closed capture or disabled watermark")
	}

	// Re-focus and click the canvas outside to blur without losing selection.
	tester.ClickAt(sc.X, sc.Y)
	if !o.wmInputFocused {
		t.Fatal("re-clicking watermark input did not focus it")
	}
	tester.ClickAt(200, 200)
	if o.wmInputFocused {
		t.Fatal("clicking canvas did not blur watermark input")
	}
	if !o.hasSel {
		t.Fatal("clicking canvas to blur watermark input unexpectedly cleared selection")
	}

	// Verify keyboard focus actually returned to the canvas so shortcuts work again.
	tester.Key(0, ui.KeyR)
	if o.tool != toolRect {
		t.Fatalf("after blurring watermark input, R did not switch to toolRect: got %v", o.tool)
	}

	// Verify persisted text in annot-styles.json after async write drains.
	a.historyJobs.Wait()
	loaded := loadAnnotStyles(a.annotStylesPath())
	if loaded[toolWatermark].WatermarkText != "ATYR123" {
		t.Fatalf("persisted WatermarkText = %q, want %q", loaded[toolWatermark].WatermarkText, "ATYR123")
	}
}

func TestWatermarkSlidersLivePreviewAndColorPreservesAlpha(t *testing.T) {
	o := testOverlay(960, 720)
	o.sess.app = &app{}
	o.sess.editor = o.sess.app.newEditor()
	o.editor = &o.sess.editor
	o.ready = true
	o.hasSel = true
	o.sel = box{X: 80, Y: 80, W: 640, H: 360}
	o.watermark.Text = "Confidential"
	tester := ui.NewTester(o.view, 960, 720)

	tester.Key(0, ui.KeyY)

	// Drag opacity slider: live preview changes effectiveWatermark without mutating committed watermark until release.
	opItem, ok := findToolbarItem(o.tb, actOpacity)
	if !ok {
		t.Fatal("opacity slider missing in watermark toolbar")
	}
	rects := numericItemRects(opItem.b)
	origAlpha := o.watermark.Color.A

	tester.Press(rects.trackLeft+rects.trackSpan*0.8, rects.trackY)
	midPreview := o.effectiveWatermark()
	if midPreview == nil || midPreview.Color.A == origAlpha {
		t.Fatalf("opacity drag did not update live preview: preview=%+v origAlpha=%d", midPreview, origAlpha)
	}
	if o.watermark.Color.A != origAlpha {
		t.Fatal("committed watermark mutated before drag release")
	}
	// Cancel drag rolls back live preview cleanly.
	tester.CancelPress()
	if o.effectiveWatermark().Color.A != origAlpha {
		t.Fatal("canceled opacity drag did not roll back preview")
	}

	// Commit opacity drag to ~60%.
	tester.Press(rects.trackLeft+rects.trackSpan*0.6, rects.trackY)
	tester.Release(rects.trackLeft+rects.trackSpan*0.6, rects.trackY)
	committedAlpha := o.watermark.Color.A
	if committedAlpha == origAlpha {
		t.Fatalf("opacity drag release did not commit new alpha: still %d", committedAlpha)
	}

	// Pick a color swatch: RGB changes while opacity alpha is preserved.
	colorItem, ok := findToolbarItem(o.tb, actColor)
	if !ok {
		t.Fatal("color swatches missing in watermark toolbar")
	}
	cc := colorItem.b.center()
	tester.ClickAt(cc.X, cc.Y)
	if o.watermark.Color.R != colorItem.swatch.R || o.watermark.Color.G != colorItem.swatch.G || o.watermark.Color.B != colorItem.swatch.B {
		t.Fatalf("color swatch did not update watermark RGB: got %+v want %+v", o.watermark.Color, colorItem.swatch)
	}
	if o.watermark.Color.A != committedAlpha {
		t.Fatalf("color swatch changed watermark alpha: got %d want %d", o.watermark.Color.A, committedAlpha)
	}

	// Commit font size change via applyStyle.
	o.sess.applyStyle(tbItem{action: actFont, size: 34, enabled: true})
	if o.watermark.Size != 34 || o.fontSize != 34 {
		t.Fatalf("font size not updated: watermark=%v editor=%v", o.watermark.Size, o.fontSize)
	}
}

func countChangedPixelsInRect(base, rendered *image.RGBA, r image.Rectangle) int {
	changed := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if base.RGBAAt(x, y) != rendered.RGBAAt(x, y) {
				changed++
			}
		}
	}
	return changed
}

func TestWatermarkFullImageCoverageAndBeautifyClip(t *testing.T) {
	wm := &watermarkLayer{
		Text:  "Pinweld 内部预览",
		Color: ui.Color{R: 128, G: 128, B: 128, A: percentToAlpha(40)},
		Size:  20,
	}

	for _, tc := range []struct {
		name string
		bg   color.RGBA
	}{
		{"white", color.RGBA{255, 255, 255, 255}},
		{"black", color.RGBA{0, 0, 0, 255}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame := image.Rect(0, 0, 480, 320)
			base := solidShot(frame, 1, tc.bg).Image
			project := &captureProject{base: base, size: box{W: 480, H: 320}, scale: 1, watermark: wm}
			out := project.render()

			quadrants := []struct {
				label string
				rect  image.Rectangle
			}{
				{"top-left", image.Rect(0, 0, 160, 110)},
				{"top-right", image.Rect(320, 0, 480, 110)},
				{"bottom-left", image.Rect(0, 210, 160, 320)},
				{"bottom-right", image.Rect(320, 210, 480, 320)},
			}
			for _, q := range quadrants {
				if n := countChangedPixelsInRect(base, out, q.rect); n == 0 {
					t.Errorf("%s background: %s quadrant had 0 watermark pixels", tc.name, q.label)
				}
			}
		})
	}

	// Verify rounded corners clip watermark cleanly and beautify does not spill watermark into margin.
	frame := image.Rect(0, 0, 320, 200)
	base := solidShot(frame, 1, color.RGBA{255, 255, 255, 255}).Image
	bStyle := (beautifyPrefs{Padding: 24, Radius: 12, Shadow: 0, Background: beautifyBackgroundCustom, Color: "#FF0000"}).resolve(1)
	job := &renderJob{
		sel:       box{W: 320, H: 200},
		scale:     1,
		base:      base,
		watermark: wm,
		rounded:   true,
		beautify:  bStyle,
	}
	styled, styledProj := job.output(true)
	if styled == nil || styledProj == nil {
		t.Fatal("beautified output returned nil")
	}
	// Top-left margin pixel of beautified frame must remain pure solid red background (no watermark bleed).
	if got := styled.RGBAAt(4, 4); got != (color.RGBA{255, 0, 0, 255}) {
		t.Fatalf("watermark bled into beautify margin: got %+v", got)
	}
	// Re-opened beautified project should not carry a second watermark layer on top of already-rendered pixels.
	if styledProj.watermark != nil {
		t.Fatalf("beautified project should not double-carry watermark: %+v", styledProj.watermark)
	}
}

func TestWatermarkProjectRoundTripAndPinChangeDetection(t *testing.T) {
	board := blankProject(240, 160, true)
	board.watermark = &watermarkLayer{
		Text:  "仅供审核使用",
		Color: ui.Color{R: 30, G: 40, B: 50, A: percentToAlpha(30)},
		Size:  22,
	}
	data, err := board.encode()
	if err != nil {
		t.Fatalf("encode watermark-only project: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("watermark-only project encoded to empty bytes")
	}
	reopened, err := decodeProject(data)
	if err != nil {
		t.Fatalf("decodeProject failed: %v", err)
	}
	if !sameWatermark(board.watermark, reopened.watermark) {
		t.Fatalf("watermark mismatch after round-trip: got %+v want %+v", reopened.watermark, board.watermark)
	}
	before, after := board.render(), reopened.render()
	if !bytes.Equal(before.Pix, after.Pix) {
		t.Fatal("rendered pixels diverged after watermark project round-trip")
	}

	// Verify malformed watermark is rejected by decodeProject.
	invalid := []byte(`{"Version":1,"Width":10,"Height":10,"Scale":1,"Base":"","Watermark":{"text":"x","size":999}}`)
	if _, err := decodeProject(invalid); err == nil {
		t.Fatal("decodeProject accepted out-of-range watermark font size")
	}

	// Verify sameWatermark detects watermark-only edits (including font family) cleanly.
	a := &watermarkLayer{Text: "V1", Color: defaultWatermarkColor, Size: 20}
	b := &watermarkLayer{Text: "V2", Color: defaultWatermarkColor, Size: 20}
	c := &watermarkLayer{Text: "V1", Color: defaultWatermarkColor, Size: 20, Family: "Courier"}
	if sameWatermark(a, b) || sameWatermark(a, c) || sameWatermark(nil, a) || !sameWatermark(nil, &watermarkLayer{Text: "   "}) {
		t.Fatal("sameWatermark change detection failed")
	}
}

func TestWatermarkFontFamilyAndTooltipAboveInput(t *testing.T) {
	dir := t.TempDir()
	regionPath := filepath.Join(dir, "last-region.json")
	a := &app{lastRegionPath: regionPath}
	t.Cleanup(a.historyJobs.Wait)

	o := testOverlay(960, 720)
	o.sess.app = a
	o.sess.editor = a.newEditor()
	o.editor = &o.sess.editor
	o.ready = true
	o.hasSel = true
	o.sel = box{X: 80, Y: 80, W: 560, H: 360}
	o.watermark.Text = "FontTest"
	tester := ui.NewTester(o.view, 960, 720)

	tester.Key(0, ui.KeyY)

	if _, ok := findToolbarItem(o.tb, actFontFamily); !ok {
		t.Fatal("watermark toolbar missing font family selector")
	}

	// Pick a non-default font family if available, and verify memory + project round-trip.
	choices := textFontChoices()
	chosen := "Courier"
	if len(choices) > 1 {
		chosen = choices[1]
	}
	o.sess.setTextFont(chosen)
	if o.watermark.Family != chosen {
		t.Fatalf("watermark font family = %q, want %q", o.watermark.Family, chosen)
	}
	a.historyJobs.Wait()
	loaded := loadAnnotStyles(a.annotStylesPath())
	if loaded[toolWatermark].FontFamily != chosen {
		t.Fatalf("persisted watermark font family = %q, want %q", loaded[toolWatermark].FontFamily, chosen)
	}

	board := blankProject(240, 160, true)
	board.watermark = o.activeWatermark()
	data, err := board.encode()
	if err != nil {
		t.Fatalf("encode project with watermark font: %v", err)
	}
	reopened, err := decodeProject(data)
	if err != nil || reopened.watermark == nil || reopened.watermark.Family != chosen {
		t.Fatalf("reopened watermark font = %+v, err=%v", reopened, err)
	}

	// Hover the font size slider: tooltip must paint above the watermark TextInput
	// (pixel inside overlapping region of tooltip and TextInput must differ from no-hover render).
	fontItem, ok := findToolbarItem(o.tb, actFont)
	if !ok {
		t.Fatal("font slider missing in watermark toolbar")
	}
	textSlot, ok := findToolbarItem(o.tb, actWatermarkText)
	if !ok {
		t.Fatal("watermark text slot missing")
	}
	withoutHover := ui.Render(o.view, 960, 720, 1)
	fc := fontItem.b.center()
	tester.Move(fc.X, fc.Y)
	withHover := ui.Render(o.view, 960, 720, 1)

	slotRect := image.Rect(int(textSlot.b.X), int(textSlot.b.Y), int(textSlot.b.maxX()), int(textSlot.b.maxY()))
	tooltipBand := image.Rect(int(fontItem.b.X)-80, int(fontItem.b.Y)-34, int(fontItem.b.maxX())+80, int(fontItem.b.Y))
	if overlap := slotRect.Intersect(tooltipBand); !overlap.Empty() {
		if countChangedPixelsInRect(withoutHover, withHover, overlap) == 0 {
			t.Fatalf("font slider hover tooltip was occluded by watermark text input in overlap %v", overlap)
		}
	} else if countChangedPixelsInRect(withoutHover, withHover, tooltipBand.Intersect(withHover.Bounds())) == 0 {
		t.Fatalf("font slider hover tooltip did not render in %v", tooltipBand)
	}
}
