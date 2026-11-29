package app

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

func TestNumericSpecClampQuantizeFormatParse(t *testing.T) {
	// Opacity 1..100% must round-trip stably through uint8 alpha bytes.
	for pct := 1; pct <= 100; pct++ {
		a := percentToAlpha(pct)
		if a == 0 {
			t.Fatalf("percentToAlpha(%d) == 0, conflicts with uninitialized color sentinel", pct)
		}
		if got := alphaToPercent(a); got != pct {
			t.Fatalf("opacity round-trip failed for %d%%: alpha=%d -> %d%%", pct, a, got)
		}
	}
	if percentToAlpha(50) != 128 {
		t.Fatalf("percentToAlpha(50) = %d, want 128", percentToAlpha(50))
	}

	cases := []struct {
		kind  numericKind
		input string
		want  float32
		ok    bool
	}{
		{numOpacity, "37", 37, true},
		{numOpacity, "37%", 37, true},
		{numOpacity, "0", 1, true},
		{numOpacity, "-5", 1, true},
		{numOpacity, "150", 100, true},
		{numOpacity, "", 0, false},
		{numOpacity, "abc", 0, false},
		{numOpacity, "NaN", 0, false},
		{numOpacity, "Inf", 0, false},
		{numWidth, "3.5", 3.5, true},
		{numWidth, "3.74", 3.5, true},
		{numWidth, "3.76", 4.0, true},
		{numWidth, "2.5pt", 2.5, true},
		{numWidth, "0.1", 0.5, true},
		{numWidth, "99", 32, true},
		{numFont, "24", 24, true},
		{numFont, "2", 6, true},
		{numFont, "500", 200, true},
		{numMosaic, "18px", 18, true},
		{numMosaic, "1", 2, true},
		{numMosaic, "99", 64, true},
		{numBlur, "12", 12, true},
		{numBlur, "0", 1, true},
		{numBlur, "40", 16, true},
	}
	for _, tc := range cases {
		got, ok := tc.kind.spec().parseInput(tc.input)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("spec(%d).parseInput(%q) = (%v, %v), want (%v, %v)", tc.kind, tc.input, got, ok, tc.want, tc.ok)
		}
	}

	if got := numWidth.spec().formatValue(4); got != "4pt" {
		t.Errorf("formatValue(4) = %q, want 4pt", got)
	}
	if got := numWidth.spec().formatValue(2.5); got != "2.5pt" {
		t.Errorf("formatValue(2.5) = %q, want 2.5pt", got)
	}
	if got := numBlur.spec().formatValue(6); got != "6σ" {
		t.Errorf("formatValue(6) = %q, want 6σ", got)
	}
}

func TestNumericSliderSnapAndEndpoints(t *testing.T) {
	rects := numericItemRects(box{X: 100, Y: 200, W: numItemDefaultW, H: tbButton})
	for _, kind := range []numericKind{numOpacity, numWidth, numFont, numMosaic, numBlur} {
		spec := kind.spec()
		if got := spec.valueAtX(rects, rects.trackLeft-20, true); got != spec.min {
			t.Errorf("kind %d left endpoint = %v, want %v", kind, got, spec.min)
		}
		if got := spec.valueAtX(rects, rects.trackLeft+rects.trackSpan+20, true); got != spec.max {
			t.Errorf("kind %d right endpoint = %v, want %v", kind, got, spec.max)
		}
		// Snapping near a preset locks onto it when snap=true (within its effective snap reach).
		preset := spec.presets[len(spec.presets)/2]
		px := rects.thumbX(spec, preset)
		if got := spec.valueAtX(rects, px+0.6, true); got != preset {
			t.Errorf("kind %d snap near preset %v gave %v", kind, preset, got)
		}
	}
	// Shift disables snapping on opacity (1..100 has ~0.6px per step so +2px shifts off 50%).
	spec := numOpacity.spec()
	px := rects.thumbX(spec, 50)
	if got := spec.valueAtX(rects, px+2.0, false); got == 50 {
		t.Errorf("expected Shift (snap=false) to move off preset 50, stayed %v", got)
	}
}

func TestNumericSliderDragCommitCancelAndUndo(t *testing.T) {
	o := testOverlay(1000, 700)
	o.ready = true
	o.sel = box{X: 80, Y: 80, W: 500, H: 360}
	o.hasSel = true
	o.tool = toolRect
	o.width = defaultStrokeWidth

	tester := ui.NewTester(o.view, 1000, 700)

	findItem := func(kind numericKind) tbItem {
		t.Helper()
		for _, it := range o.tb.items {
			if it.numeric == kind {
				return it
			}
		}
		t.Fatalf("numeric item %d not found in toolbar", kind)
		return tbItem{}
	}

	// Draw a rectangle, select it, then drag the stroke width slider outside the panel.
	tester.Press(120, 120)
	tester.Move(260, 220)
	tester.Release(260, 220)
	if len(o.annots.list) != 1 {
		t.Fatalf("expected 1 rect, got %d", len(o.annots.list))
	}
	tester.Key(0, ui.KeyEscape) // back to select tool
	tester.ClickAt(120, 170)     // select left edge of rect
	if o.annots.selected() != 0 {
		t.Fatalf("rect not selected, got %d", o.annots.selected())
	}

	undoBefore := len(o.annots.past)
	widthItem := findItem(numWidth)
	rects := numericItemRects(widthItem.b)

	// Press track and drag far right (outside toolbar panel), verify live preview without mutating annots.list.
	midX := rects.trackLeft + rects.trackSpan*0.5
	tester.Move(midX, rects.trackY)
	tester.Press(midX, rects.trackY)
	tester.Move(rects.trackLeft+rects.trackSpan+80, rects.trackY)
	if o.annots.list[0].width != defaultStrokeWidth {
		t.Fatalf("annots.list mutated mid-drag: got %v, want %v", o.annots.list[0].width, defaultStrokeWidth)
	}
	if prev := o.previewAnnot(0).width; prev != numWidth.spec().max {
		t.Fatalf("live preview width = %v, want %v", prev, numWidth.spec().max)
	}
	if len(o.annots.past) != undoBefore {
		t.Fatalf("undo history grew mid-drag: %d vs %d", len(o.annots.past), undoBefore)
	}

	// Release commits exactly 1 undo step.
	tester.Release(rects.trackLeft+rects.trackSpan+80, rects.trackY)
	if o.annots.list[0].width != numWidth.spec().max {
		t.Fatalf("committed width = %v, want %v", o.annots.list[0].width, numWidth.spec().max)
	}
	if len(o.annots.past) != undoBefore+1 {
		t.Fatalf("undo entries = %d, want %d", len(o.annots.past), undoBefore+1)
	}

	// Dragging and canceling via CancelPress must leave annotation & undo stack untouched.
	undoBefore = len(o.annots.past)
	widthItem = findItem(numWidth)
	rects = numericItemRects(widthItem.b)
	tester.Press(rects.trackLeft, rects.trackY)
	tester.CancelPress()
	if o.annots.list[0].width != numWidth.spec().max {
		t.Fatalf("CancelPress changed width to %v", o.annots.list[0].width)
	}
	if len(o.annots.past) != undoBefore {
		t.Fatalf("CancelPress mutated undo stack")
	}

	// Dragging and pressing Escape cancels only the drag, keeping selection & value.
	tester.Press(rects.trackLeft, rects.trackY)
	tester.Key(0, ui.KeyEscape)
	tester.Release(rects.trackLeft, rects.trackY)
	if o.annots.selected() != 0 || o.annots.list[0].width != numWidth.spec().max {
		t.Fatalf("Escape during drag broke selection=%d width=%v", o.annots.selected(), o.annots.list[0].width)
	}

	// Dragging away and back to original value must not record an undo entry.
	origX := rects.thumbX(numWidth.spec(), numWidth.spec().max)
	tester.Press(rects.trackLeft, rects.trackY)
	tester.Move(origX, rects.trackY)
	tester.Release(origX, rects.trackY)
	if len(o.annots.past) != undoBefore {
		t.Fatalf("no-op drag recorded undo entry: %d vs %d", len(o.annots.past), undoBefore)
	}

	// Cmd+Z during drag discards preview and undoes the prior committed width change.
	tester.Press(rects.trackLeft, rects.trackY)
	tester.Key(ui.Cmd, ui.KeyZ)
	tester.Release(rects.trackLeft, rects.trackY)
	if o.annots.list[0].width != defaultStrokeWidth {
		t.Fatalf("Cmd+Z during drag did not restore width: got %v, want %v", o.annots.list[0].width, defaultStrokeWidth)
	}
}

func TestNumericWheelDiscreteAndTrackpad(t *testing.T) {
	o := testOverlay(1000, 700)
	o.ready = true
	o.sel = box{X: 80, Y: 80, W: 500, H: 360}
	o.hasSel = true
	o.tool = toolRect
	o.width = 4

	tester := ui.NewTester(o.view, 1000, 700)
	var widthItem tbItem
	for _, it := range o.tb.items {
		if it.numeric == numWidth {
			widthItem = it
			break
		}
	}
	if widthItem.numeric == numNone {
		t.Fatal("width slider missing")
	}
	center := widthItem.b.center()

	// Discrete wheel up (negative DY) steps by +0.5pt regardless of magnitude (e.g. -40).
	tester.Wheel(center.X, center.Y, 0, -40)
	if o.width != 4.5 {
		t.Fatalf("discrete wheel up gave width=%v, want 4.5", o.width)
	}
	tester.Wheel(center.X, center.Y, 0, 40)
	if o.width != 4 {
		t.Fatalf("discrete wheel down gave width=%v, want 4", o.width)
	}

	// Precise trackpad accumulates until 12 DIP.
	tester.Scroll(center.X, center.Y, 0, -5)
	if o.width != 4 {
		t.Fatalf("small trackpad scroll moved too early: width=%v", o.width)
	}
	tester.Scroll(center.X, center.Y, 0, -8)
	if o.width != 4.5 {
		t.Fatalf("accumulated trackpad scroll gave width=%v, want 4.5", o.width)
	}
}

func TestNumericInlineInputEnterEscAndOutsideClick(t *testing.T) {
	o := testOverlay(1000, 700)
	o.ready = true
	o.sel = box{X: 80, Y: 80, W: 500, H: 360}
	o.hasSel = true
	o.tool = toolRect
	o.width = 2

	tester := ui.NewTester(o.view, 1000, 700)
	findItem := func(kind numericKind) tbItem {
		t.Helper()
		for _, it := range o.tb.items {
			if it.numeric == kind {
				return it
			}
		}
		t.Fatalf("numeric item %d not found", kind)
		return tbItem{}
	}

	// Click readout -> select all -> type "12.5" -> Enter commits.
	wItem := findItem(numWidth)
	wRects := numericItemRects(wItem.b)
	rc := wRects.readout.center()
	tester.ClickAt(rc.X, rc.Y)
	if o.sess.numEdit == nil {
		t.Fatal("clicking readout did not open inline numeric edit")
	}
	tester.Type("12.5")
	tester.Key(0, ui.KeyEnter)
	if o.sess.numEdit != nil {
		t.Fatal("Enter did not close numeric edit")
	}
	if o.width != 12.5 {
		t.Fatalf("inline Enter committed width=%v, want 12.5", o.width)
	}

	// Invalid input on Enter stays open and keeps previous value; Escape cancels.
	wItem = findItem(numWidth)
	rc = numericItemRects(wItem.b).readout.center()
	tester.ClickAt(rc.X, rc.Y)
	tester.Type("xyz")
	tester.Key(0, ui.KeyEnter)
	if o.sess.numEdit == nil {
		t.Fatal("invalid input closed edit on Enter")
	}
	if o.width != 12.5 {
		t.Fatalf("invalid input altered width to %v", o.width)
	}
	tester.Key(0, ui.KeyEscape)
	if o.sess.numEdit != nil || o.width != 12.5 || o.tool != toolRect {
		t.Fatalf("Escape in inline edit leaked: edit=%v width=%v tool=%v", o.sess.numEdit, o.width, o.tool)
	}

	// Click opacity readout, type "63", then click canvas outside -> commits without drawing a rect.
	oItem := findItem(numOpacity)
	orc := numericItemRects(oItem.b).readout.center()
	tester.ClickAt(orc.X, orc.Y)
	tester.Type("63")
	tester.ClickAt(150, 150) // inside selection canvas
	if o.sess.numEdit != nil {
		t.Fatal("outside canvas click did not finish inline edit")
	}
	if got := alphaToPercent(o.color.A); got != 63 {
		t.Fatalf("outside click opacity = %d%%, want 63%%", got)
	}
	if len(o.annots.list) != 0 {
		t.Fatalf("outside click accidentally drew %d annotations", len(o.annots.list))
	}

	// Clicking another toolbar button (e.g. Dash) commits pending input and executes that button.
	wItem = findItem(numWidth)
	rc = numericItemRects(wItem.b).readout.center()
	tester.ClickAt(rc.X, rc.Y)
	tester.Type("9")
	var dashCenter pt
	for _, it := range o.tb.items {
		if it.action == actDash {
			dashCenter = it.b.center()
			break
		}
	}
	tester.ClickAt(dashCenter.X, dashCenter.Y)
	if o.width != 9 || !o.dashed {
		t.Fatalf("clicking dash while editing width gave width=%v dashed=%v, want 9/true", o.width, o.dashed)
	}
}

func TestNumericBlurRebakeOnceOnReleaseAndCancelSafe(t *testing.T) {
	var bakeCalls atomic.Int32
	origBaker := blurBaker
	blurBaker = func(mark annot, shots []screen.Shot) *image.RGBA {
		bakeCalls.Add(1)
		return origBaker(mark, shots)
	}
	t.Cleanup(func() { blurBaker = origBaker })

	o := testOverlay(900, 620)
	o.shot = gradientShot(900, 620)
	o.bmp = ui.NewBitmap(o.shot.Image)
	o.ready = true
	o.sel = box{X: 50, Y: 50, W: 400, H: 300}
	o.hasSel = true
	o.tool = toolBlur
	o.blurStrength = 6

	tester := ui.NewTester(o.view, 900, 620)
	// Draw one blur region.
	tester.Press(80, 80)
	tester.Move(180, 160)
	tester.Release(180, 160)
	if len(o.annots.list) != 1 || bakeCalls.Load() != 1 {
		t.Fatalf("initial blur failed: annots=%d bakes=%d", len(o.annots.list), bakeCalls.Load())
	}

	// Select the blur annotation.
	tester.Key(0, ui.KeyEscape)
	tester.ClickAt(120, 120)
	if o.annots.selected() != 0 {
		t.Fatalf("blur annot not selected: %d", o.annots.selected())
	}

	var blurItem tbItem
	for _, it := range o.tb.items {
		if it.numeric == numBlur {
			blurItem = it
			break
		}
	}
	if blurItem.numeric == numNone {
		t.Fatal("blur slider missing")
	}
	rects := numericItemRects(blurItem.b)

	// Sweep across the track 15 times: zero bakes during drag, exactly 1 on release.
	tester.Press(rects.trackLeft, rects.trackY)
	for i := 1; i <= 15; i++ {
		x := rects.trackLeft + rects.trackSpan*float32(i)/15
		tester.Move(x, rects.trackY)
	}
	if bakeCalls.Load() != 1 {
		t.Fatalf("drag triggered blur rebake mid-drag: calls=%d, want 1", bakeCalls.Load())
	}
	if o.tb.panel.empty() {
		t.Fatal("toolbar disappeared during blur drag")
	}

	tester.Release(rects.trackLeft+rects.trackSpan, rects.trackY)
	if bakeCalls.Load() != 2 {
		t.Fatalf("release bake count = %d, want 2", bakeCalls.Load())
	}
	if got := o.annots.list[0].mosaic().block; got != 16 {
		t.Fatalf("committed blur strength = %d, want 16", got)
	}

	// Single Cmd+Z restores both strength and previous bitmap.
	tester.Key(ui.Cmd, ui.KeyZ)
	if got := o.annots.list[0].mosaic().block; got != 6 {
		t.Fatalf("undo blur strength = %d, want 6", got)
	}

	// Wheel scroll on selected blur debounces and bakes only once after 200ms.
	center := blurItem.b.center()
	tester.Wheel(center.X, center.Y, 0, -40)
	tester.Wheel(center.X, center.Y, 0, -40)
	tester.Wheel(center.X, center.Y, 0, -40)
	if bakeCalls.Load() != 2 {
		t.Fatalf("blur wheel baked before debounce: calls=%d", bakeCalls.Load())
	}
	tester.Advance(250 * time.Millisecond)
	if bakeCalls.Load() != 3 {
		t.Fatalf("blur wheel did not bake once after debounce: calls=%d, want 3", bakeCalls.Load())
	}
	if got := o.annots.list[0].mosaic().block; got != 9 {
		t.Fatalf("debounced blur strength = %d, want 9", got)
	}
}

func TestPerToolStyleMemoryPersistenceAndIsolation(t *testing.T) {
	dir := t.TempDir()
	regionPath := filepath.Join(dir, "last-region.json")

	a := &app{lastRegionPath: regionPath}
	s := &session{app: a, editor: a.newEditor()}
	s.hasSel = true
	s.sel = box{X: 10, Y: 10, W: 300, H: 200}

	// Set different widths for rect and pen, different font sizes for text and watermark,
	// plus mosaic block and blur strength.
	s.useTool(toolRect)
	s.applyStyle(tbItem{action: actWidth, width: 7.5, enabled: true})
	s.useTool(toolPen)
	if s.width != defaultStrokeWidth {
		t.Fatalf("pen leaked rect width: got %v, want %v", s.width, defaultStrokeWidth)
	}
	s.applyStyle(tbItem{action: actWidth, width: 3.5, enabled: true})

	s.useTool(toolText)
	s.applyStyle(tbItem{action: actFont, size: 36, enabled: true})
	s.useTool(toolWatermark)
	if s.fontSize != defaultFontSize {
		t.Fatalf("watermark leaked text fontSize: got %v, want %v", s.fontSize, defaultFontSize)
	}
	s.applyStyle(tbItem{action: actFont, size: 48, enabled: true})

	s.useTool(toolMosaic)
	s.applyStyle(tbItem{action: actMosaic, tool: toolMosaic, size: 22, enabled: true})
	s.useTool(toolBlur)
	s.applyStyle(tbItem{action: actMosaic, tool: toolBlur, size: 11, enabled: true})

	// Switching back verifies runtime isolation.
	s.useTool(toolRect)
	if s.width != 7.5 {
		t.Fatalf("rect width lost: got %v, want 7.5", s.width)
	}
	s.useTool(toolPen)
	if s.width != 3.5 {
		t.Fatalf("pen width lost: got %v, want 3.5", s.width)
	}

	// Editing only opacity on a selected old rect must NOT overwrite rect's remembered width.
	s.annots.list = append(s.annots.list, annot{tool: toolRect, color: ui.RGB(255, 0, 0), width: 12})
	s.useTool(toolSelect)
	s.annots.selectAt(0)
	s.applyStyle(tbItem{action: actOpacity, size: 40, enabled: true})
	s.useTool(toolRect)
	if s.width != 7.5 {
		t.Fatalf("editing opacity on old rect overwrote remembered width: got %v, want 7.5", s.width)
	}
	if alphaToPercent(s.color.A) != 40 {
		t.Fatalf("rect opacity not remembered: got %d%%, want 40%%", alphaToPercent(s.color.A))
	}

	// Wait for async disk persistence and reload into a fresh app instance.
	a.historyJobs.Wait()
	stylesPath := filepath.Join(dir, annotStylesFile)
	loaded := loadAnnotStyles(stylesPath)
	b := &app{lastRegionPath: regionPath, annotStyles: loaded}
	ed := b.newEditor()

	ed.useTool(toolRect)
	if ed.width != 7.5 {
		t.Errorf("reloaded rect width = %v, want 7.5", ed.width)
	}
	ed.useTool(toolPen)
	if ed.width != 3.5 {
		t.Errorf("reloaded pen width = %v, want 3.5", ed.width)
	}
	ed.useTool(toolText)
	if ed.fontSize != 36 {
		t.Errorf("reloaded text fontSize = %v, want 36", ed.fontSize)
	}
	ed.useTool(toolWatermark)
	if ed.fontSize != 48 {
		t.Errorf("reloaded watermark fontSize = %v, want 48", ed.fontSize)
	}
	ed.useTool(toolMosaic)
	if ed.block != 22 {
		t.Errorf("reloaded mosaic block = %d, want 22", ed.block)
	}
	ed.useTool(toolBlur)
	if ed.blurStrength != 11 {
		t.Errorf("reloaded blur strength = %d, want 11", ed.blurStrength)
	}

	// Concurrent session commits to different tools must both survive.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		b.rememberToolNumeric(toolArrow, numWidth, 9.5)
	}()
	go func() {
		defer wg.Done()
		b.rememberToolNumeric(toolEllipse, numWidth, 5.5)
	}()
	wg.Wait()
	b.historyJobs.Wait()
	merged := loadAnnotStyles(stylesPath)
	if merged[toolArrow].Width != 9.5 || merged[toolEllipse].Width != 5.5 || merged[toolRect].Width != 7.5 {
		t.Fatalf("concurrent style merge lost updates: %+v", merged)
	}

	// Corrupt JSON and unknown version degrade cleanly to defaults.
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadAnnotStyles(badPath); got != ([toolCount]toolStyleMemory{}) {
		t.Fatalf("corrupt file did not return zero defaults: %+v", got)
	}
	if err := os.WriteFile(badPath, []byte(`{"version":99,"tools":{"tool.rect":{"width":10}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadAnnotStyles(badPath); got != ([toolCount]toolStyleMemory{}) {
		t.Fatalf("unknown version did not return zero defaults: %+v", got)
	}
}

func TestCustomNumericValuesProjectRoundTrip(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 200, 120))
	proj := &captureProject{
		base:  base,
		size:  box{W: 200, H: 120},
		scale: 1,
		marks: []annot{
			{tool: toolRect, color: ui.Color{R: 255, G: 0, B: 0, A: percentToAlpha(37)}, width: 11.5, from: pt{X: 10, Y: 10}, to: pt{X: 80, Y: 60}, data: cornerRadius(6)},
			{tool: toolText, color: ui.Color{R: 10, G: 20, B: 30, A: percentToAlpha(83)}, width: 2, from: pt{X: 20, Y: 70}, to: pt{X: 20, Y: 70}, data: textMark{value: "hi", size: 42}},
		},
	}
	data, err := proj.encode()
	if err != nil {
		t.Fatalf("encode failed: %v", err)
	}
	decoded, err := decodeProject(data)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if len(decoded.marks) != 2 {
		t.Fatalf("marks = %d, want 2", len(decoded.marks))
	}
	if math.Abs(float64(decoded.marks[0].width-11.5)) > 0.001 || alphaToPercent(decoded.marks[0].color.A) != 37 {
		t.Fatalf("rect custom numeric lost on round-trip: %+v", decoded.marks[0])
	}
	if decoded.marks[1].text().size != 42 || alphaToPercent(decoded.marks[1].color.A) != 83 {
		t.Fatalf("text custom numeric lost on round-trip: %+v", decoded.marks[1])
	}
}
