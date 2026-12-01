package app

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

// testOverlay makes an overlay of a size, sharing an editor with a session
// of its own, as a display of a capture would.
func testOverlay(w, h int) *overlay {
	s := &session{}
	s.hasSel = true
	o := &overlay{sess: s, editor: &s.editor, size: image.Pt(w, h)}
	s.overlays = []*overlay{o}
	s.active = o
	return o
}

func TestBoxBetween(t *testing.T) {
	got := boxBetween(pt{X: 30, Y: 40}, pt{X: 10, Y: 10})
	want := box{X: 10, Y: 10, W: 20, H: 30}
	if got != want {
		t.Errorf("boxBetween = %+v, want %+v", got, want)
	}
}

func TestBoxClamp(t *testing.T) {
	area := box{W: 100, H: 80}
	cases := []struct{ in, want box }{
		// Inside: untouched.
		{box{X: 10, Y: 10, W: 20, H: 20}, box{X: 10, Y: 10, W: 20, H: 20}},
		// Off the right and the bottom: moved back inside.
		{box{X: 90, Y: 70, W: 20, H: 20}, box{X: 80, Y: 60, W: 20, H: 20}},
		// Larger than the area: shrunk, then moved.
		{box{X: -5, Y: -5, W: 200, H: 200}, box{X: 0, Y: 0, W: 100, H: 80}},
	}
	for _, c := range cases {
		if got := c.in.clamp(area); got != c.want {
			t.Errorf("%+v clamped = %+v, want %+v", c.in, got, c.want)
		}
	}
}

func TestBoxPixels(t *testing.T) {
	// A selection of 10×5 points on a Retina display, in a window that sits
	// 20 points below the display's corner: the crop is at its pixel, twice
	// the point.
	got := (box{X: 5, Y: 6, W: 10, H: 5}).pixels(2, image.Pt(0, 40))
	want := image.Rect(10, 52, 30, 62)
	if got != want {
		t.Errorf("pixels = %v, want %v", got, want)
	}
}

func TestBoxIntersect(t *testing.T) {
	a := box{X: 10, Y: 10, W: 100, H: 50}
	if got, want := a.intersected(box{X: 60, Y: 0, W: 100, H: 100}), (box{X: 60, Y: 10, W: 50, H: 50}); got != want {
		t.Errorf("intersection = %+v, want %+v", got, want)
	}
	if !a.covers(box{X: 0, Y: 0, W: 20, H: 20}) {
		t.Error("a box that reaches into another did not cover it")
	}
	if a.covers(box{X: 200, Y: 0, W: 10, H: 10}) {
		t.Error("a box far away covered")
	}
}

func TestDistToSegment(t *testing.T) {
	a, b := pt{X: 0, Y: 0}, pt{X: 10, Y: 0}
	if d := distToSegment(pt{X: 5, Y: 3}, a, b); d != 3 {
		t.Errorf("distance above the middle = %v, want 3", d)
	}
	if d := distToSegment(pt{X: -3, Y: 4}, a, b); d != 5 {
		t.Errorf("distance past the end = %v, want 5", d)
	}
}

// TestDraggedRegion checks that Shift draws a square and Alt one from the
// point pressed outward.
func TestDraggedRegion(t *testing.T) {
	start := pt{X: 100, Y: 100}
	end := pt{X: 200, Y: 150}
	if got, want := draggedRegion(start, end, 0), (box{X: 100, Y: 100, W: 100, H: 50}); got != want {
		t.Errorf("plain drag = %+v, want %+v", got, want)
	}
	if got := draggedRegion(start, end, ui.Shift); got.W != got.H || got.W != 100 {
		t.Errorf("Shift drag = %+v, want a square of 100", got)
	}
	// Up and to the left, the point pressed stays one corner of the square.
	if got, want := draggedRegion(start, pt{X: 50, Y: 60}, ui.Shift), (box{X: 50, Y: 50, W: 50, H: 50}); got != want {
		t.Errorf("Shift drag up and left = %+v, want %+v", got, want)
	}
	if got, want := draggedRegion(start, end, ui.Alt), (box{X: 0, Y: 50, W: 200, H: 100}); got != want {
		t.Errorf("Alt drag = %+v, want %+v", got, want)
	}
}

// TestKeepAspect checks that a grip drag of a square stays one with Shift.
func TestKeepAspect(t *testing.T) {
	square := box{X: 0, Y: 0, W: 100, H: 100}
	next := resizeSelection(square, handleSE, pt{X: 300, Y: 150})
	got := keepAspect(square, next, handleSE)
	if got.W != got.H || got.W != 300 {
		t.Errorf("grip drag with Shift = %+v, want a square of 300", got)
	}
	// The corner opposite the grip stays where it was.
	nw := keepAspect(square, resizeSelection(square, handleNW, pt{X: 50, Y: 20}), handleNW)
	if nw.maxX() != 100 || nw.maxY() != 100 {
		t.Errorf("the far corner moved: %+v", nw)
	}
	if nw.W != nw.H {
		t.Errorf("the shape changed: %+v", nw)
	}
	// The grips of the middle of a side keep the shape too.
	e := keepAspect(square, resizeSelection(square, handleE, pt{X: 200, Y: 100}), handleE)
	if e.W != 200 || e.H != 200 {
		t.Errorf("the east grip = %+v, want 200x200", e)
	}
}

func TestSelectionHandle(t *testing.T) {
	sel := box{X: 100, Y: 100, W: 200, H: 100}
	cases := []struct {
		p    pt
		want handle
	}{
		{pt{X: 100, Y: 100}, handleNW},
		{pt{X: 300, Y: 100}, handleNE},
		{pt{X: 100, Y: 200}, handleSW},
		{pt{X: 300, Y: 200}, handleSE},
		{pt{X: 200, Y: 101}, handleN},
		{pt{X: 200, Y: 199}, handleS},
		{pt{X: 101, Y: 150}, handleW},
		{pt{X: 299, Y: 150}, handleE},
		{pt{X: 200, Y: 150}, handleNone},
		{pt{X: 50, Y: 50}, handleNone},
	}
	for _, c := range cases {
		if got := selectionHandle(sel, c.p); got != c.want {
			t.Errorf("selectionHandle(%+v) = %v, want %v", c.p, got, c.want)
		}
	}
}

func TestResizeSelection(t *testing.T) {
	sel := box{X: 100, Y: 100, W: 200, H: 100}
	cases := []struct {
		h    handle
		p    pt
		want box
	}{
		{handleE, pt{X: 350, Y: 150}, box{X: 100, Y: 100, W: 250, H: 100}},
		{handleS, pt{X: 200, Y: 260}, box{X: 100, Y: 100, W: 200, H: 160}},
		{handleNW, pt{X: 120, Y: 80}, box{X: 120, Y: 80, W: 180, H: 120}},
		// Dragged past the opposite side: flipped, not inside out.
		{handleW, pt{X: 340, Y: 150}, box{X: 300, Y: 100, W: 40, H: 100}},
	}
	for _, c := range cases {
		if got := resizeSelection(sel, c.h, c.p); got != c.want {
			t.Errorf("resizeSelection(%v, %+v) = %+v, want %+v", c.h, c.p, got, c.want)
		}
	}
}

func TestNudge(t *testing.T) {
	// The arrows resize the selection by a point, Command with them moves
	// it, and Shift makes the step ten.
	o := testOverlay(400, 300)
	o.sel = box{X: 100, Y: 100, W: 100, H: 100}
	o.sess.nudge(ui.KeyRight, false, false)
	if want := (box{X: 100, Y: 100, W: 101, H: 100}); o.sel != want {
		t.Errorf("an arrow right resized to %+v, want %+v", o.sel, want)
	}
	o.sess.nudge(ui.KeyRight, false, true)
	if want := (box{X: 100, Y: 100, W: 111, H: 100}); o.sel != want {
		t.Errorf("Shift with it resized to %+v, want %+v", o.sel, want)
	}
	o.sess.nudge(ui.KeyLeft, false, false)
	if want := (box{X: 99, Y: 100, W: 112, H: 100}); o.sel != want {
		t.Errorf("an arrow left resized to %+v, want %+v", o.sel, want)
	}
	o.sess.nudge(ui.KeyLeft, true, false)
	if want := (box{X: 98, Y: 100, W: 112, H: 100}); o.sel != want {
		t.Errorf("Command with it moved to %+v, want %+v", o.sel, want)
	}
	// It stays inside the window, and a point thick.
	o.sel = box{X: 390, Y: 290, W: 10, H: 10}
	o.sess.nudge(ui.KeyRight, false, true)
	o.sess.nudge(ui.KeyDown, false, true)
	if o.sel.maxX() > 400 || o.sel.maxY() > 300 || o.sel.X < 0 || o.sel.Y < 0 {
		t.Errorf("a selection at the edge grew past it: %+v", o.sel)
	}
	if o.sel.W < 10 || o.sel.H < 10 {
		t.Errorf("the arrows shrank a selection: %+v", o.sel)
	}
}

func TestPixelate(t *testing.T) {
	// Two halves, black and white: a block of them is a block of the
	// picture, and the result is smaller than the part it covers.
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			c := color.RGBA{R: 255, G: 255, B: 255, A: 255}
			if x < 20 {
				c = color.RGBA{A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	blocks := pixelate(img, image.Rect(0, 0, 40, 40), 10)
	if blocks == nil {
		t.Fatal("pixelate returned nothing")
	}
	w, h := blocks.Size()
	if w != 4 || h != 4 {
		t.Errorf("pixelate = %dx%d, want 4x4", w, h)
	}
	if pixelate(img, image.Rect(50, 50, 60, 60), 10) != nil {
		t.Error("a region outside the picture gave blocks")
	}
}

// TestAnnotHit checks that a frame is taken by its outline alone, so that a
// drag inside it moves what the selection holds, and that a filled shape is
// taken anywhere.
func TestAnnotHit(t *testing.T) {
	frame := annot{tool: toolRect, from: pt{X: 10, Y: 10}, to: pt{X: 110, Y: 60}, width: 2}
	if !frame.hit(pt{X: 60, Y: 11}) {
		t.Error("the top edge was not found")
	}
	if frame.hit(pt{X: 60, Y: 35}) {
		t.Error("the middle of a frame was taken for its outline")
	}
	filled := annot{tool: toolMosaic, from: pt{X: 10, Y: 10}, to: pt{X: 110, Y: 60}, width: 2}
	if !filled.hit(pt{X: 60, Y: 35}) {
		t.Error("the middle of a mosaic was not found")
	}
	curve := annot{tool: toolEllipse, from: pt{X: 0, Y: 0}, to: pt{X: 100, Y: 100}, width: 2}
	if !curve.hit(pt{X: 50, Y: 1}) {
		t.Error("the top of an ellipse was not found")
	}
	if curve.hit(pt{X: 50, Y: 50}) {
		t.Error("the middle of an ellipse was taken for its curve")
	}
}

// TestAnnotKindsCoverTools checks that every tool that draws has a kind in
// the table: a tool added without one would take no room, never be found,
// and draw nothing.
func TestAnnotKindsCoverTools(t *testing.T) {
	for _, tool := range toolRow {
		if tool == toolSelect || tool == toolEraser {
			continue // they draw no annotations
		}
		k := annotKinds[tool]
		if k.localBounds == nil || k.hit == nil || k.paint == nil {
			t.Errorf("%v has no annotation behaviour", tool)
		}
	}
}

// TestAnnotTurned checks that an annotation turned by a quarter is taken
// where it shows, and not where it was drawn.
func TestAnnotTurned(t *testing.T) {
	a := annot{tool: toolRect, from: pt{X: 0, Y: 0}, to: pt{X: 100, Y: 50}, width: 2}
	a.rot = 90
	// The middle of the top edge turns to the right of the center.
	if !a.hit(pt{X: 75, Y: 25}) {
		t.Error("the turned frame was not found where it shows")
	}
	if a.hit(pt{X: 50, Y: 1}) {
		t.Error("the turned frame was found where it was drawn")
	}
	if a.center() != (pt{X: 50, Y: 25}) {
		t.Errorf("the center of a turned annotation moved: %+v", a.center())
	}
	b := a.bounds()
	if !b.contains(pt{X: 75, Y: 25}) {
		t.Errorf("the bounds of a turned annotation miss it: %+v", b)
	}
	// A quarter turn makes the box tall and narrow instead of wide.
	if b.H <= b.W {
		t.Errorf("the turned bounds = %+v, want them taller than wide", b)
	}
}

// TestAnnotMoved checks that a drag shifts a stroke whole, and leaves the
// annotation it came from as it was.
func TestAnnotMoved(t *testing.T) {
	pen := annot{tool: toolPen, from: pt{X: 0, Y: 0}, data: strokePoints{{X: 1, Y: 1}, {X: 2, Y: 2}}}
	moved := pen.moved(10, 20)
	if moved.from != (pt{X: 10, Y: 20}) || moved.points()[0] != (pt{X: 11, Y: 21}) {
		t.Errorf("moved = %+v", moved)
	}
	if pen.points()[0] != (pt{X: 1, Y: 1}) {
		t.Errorf("the stroke moved under the copy: %+v", pen.points())
	}
}

func TestAnnotsUndoRedo(t *testing.T) {
	var a annots
	a.add(annot{tool: toolRect})
	a.add(annot{tool: toolArrow})
	if len(a.list) != 2 || !a.canUndo() || a.canRedo() {
		t.Fatalf("after two additions: %d, undo %v, redo %v", len(a.list), a.canUndo(), a.canRedo())
	}
	a.undo()
	if len(a.list) != 1 || a.list[0].tool != toolRect {
		t.Fatalf("after undo: %+v", a.list)
	}
	a.redo()
	if len(a.list) != 2 || a.list[1].tool != toolArrow {
		t.Fatalf("after redo: %+v", a.list)
	}
	// A new annotation drops what redo would have brought back.
	a.undo()
	a.add(annot{tool: toolNumber, data: badgeNumber(3)})
	if a.canRedo() {
		t.Error("an addition kept the redo")
	}
	a.removeAt(0)
	if len(a.list) != 1 || a.list[0].tool != toolNumber {
		t.Fatalf("after removing the first: %+v", a.list)
	}
}

func TestAnnotsLastAt(t *testing.T) {
	var a annots
	a.add(annot{tool: toolRect, from: pt{X: 0, Y: 0}, to: pt{X: 100, Y: 100}, width: 2})
	a.add(annot{tool: toolArrow, from: pt{X: 200, Y: 200}, to: pt{X: 300, Y: 300}, width: 2})
	if i := a.lastAt(pt{X: 50, Y: 0}); i != 0 {
		t.Errorf("a point on the rectangle found %d", i)
	}
	if i := a.lastAt(pt{X: 50, Y: 50}); i != -1 {
		t.Errorf("a point inside the empty rectangle found %d", i)
	}
	if i := a.lastAt(pt{X: 250, Y: 250}); i != 1 {
		t.Errorf("a point on the arrow found %d", i)
	}
	if i := a.lastAt(pt{X: 150, Y: 20}); i != -1 {
		t.Errorf("a point on neither found %d", i)
	}
}

func TestBadgeNumbers(t *testing.T) {
	var a annots
	a.add(annot{tool: toolNumber, data: badgeNumber(a.nextNumber())})
	a.add(annot{tool: toolNumber, data: badgeNumber(a.nextNumber())})
	if len(a.list) != 2 || a.list[0].number() != 1 || a.list[1].number() != 2 {
		t.Fatalf("badges = %+v", a.list)
	}
	// Undoing a badge frees its number: the next one fills the gap instead
	// of skipping it.
	a.undo()
	if n := a.nextNumber(); n != 2 {
		t.Errorf("after undoing the second badge, the next = %d, want 2", n)
	}
}

// TestUndoRestoresSelection checks that dropping the annotations with the
// selection can be undone, and that the selection comes back with them.
func TestUndoRestoresSelection(t *testing.T) {
	o := testOverlay(400, 300)
	o.sel = box{X: 10, Y: 20, W: 100, H: 50}
	o.hasSel = true
	o.annots.add(annot{tool: toolRect, from: pt{X: 20, Y: 30}, to: pt{X: 60, Y: 70}})
	o.resetSelection()
	if o.hasSel || len(o.annots.list) != 0 {
		t.Fatalf("reset left the selection %v and %d annotations", o.hasSel, len(o.annots.list))
	}
	o.annots.undo()
	if !o.hasSel || o.sel != (box{X: 10, Y: 20, W: 100, H: 50}) || len(o.annots.list) != 1 {
		t.Errorf("undo brought back selection %+v (there %v) and %d annotations",
			o.sel, o.hasSel, len(o.annots.list))
	}
}

// TestRenderJobOutlivesCapture checks that a render job keeps what it needs
// after the capture closes, as the copy renders behind the window.
func TestRenderJobOutlivesCapture(t *testing.T) {
	o := testOverlay(400, 300)
	o.sess.app = &app{}
	o.shot = &screen.Shot{
		Display: screen.Display{Bounds: image.Rect(0, 0, 400, 300), Scale: 1},
		Image:   image.NewRGBA(image.Rect(0, 0, 400, 300)),
	}
	o.sel = box{X: 10, Y: 20, W: 100, H: 50}
	o.hasSel = true
	o.annots.add(annot{tool: toolRect, color: ui.RGB(255, 0, 0), width: 2,
		from: pt{X: 20, Y: 30}, to: pt{X: 60, Y: 70}})
	job := o.sess.renderJob()
	if job == nil {
		t.Fatal("the capture made no render job")
	}
	o.sess.close()
	img := job.render()
	if img == nil {
		t.Fatal("the job rendered nothing after the capture closed")
	}
	if got, want := img.Bounds(), image.Rect(0, 0, 100, 50); got != want {
		t.Errorf("render after close = %v, want %v", got, want)
	}
}

// TestMosaicRebakesAfterMove checks that a moved mosaic takes its pixels
// again where it lands, not the ones under where it began.
func TestMosaicRebakesAfterMove(t *testing.T) {
	o := testOverlay(400, 300)
	img := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), A: 255})
		}
	}
	o.shot = &screen.Shot{
		Display: screen.Display{Bounds: image.Rect(0, 0, 400, 300), Scale: 1},
		Image:   img,
	}
	a := annot{tool: toolMosaic, from: pt{X: 10, Y: 10}, to: pt{X: 50, Y: 50}}
	a.data = mosaicMark{block: 8}
	if !finishMosaic(o.sess, &a) {
		t.Fatal("the mosaic did not bake")
	}
	o.annots.list = []annot{a}
	before := o.annots.list[0].mosaic()
	o.annots.list[0] = o.annots.list[0].moved(200, 0)
	o.sess.rebakeMosaic(0)
	if after := o.annots.list[0].mosaic(); after.bitmap == before.bitmap || after.block != before.block {
		t.Error("the mosaic kept the pixels of where it was")
	}
}

// TestRenderPaintsAnnotations renders annotations as the export does, and
// reads the picture back: the same paint code draws on the screen and into
// the file, so a pixel of it says both work.
func TestRenderPaintsAnnotations(t *testing.T) {
	list := []annot{
		{tool: toolRect, color: ui.RGB(255, 0, 0), width: 4, from: pt{X: 10, Y: 10}, to: pt{X: 90, Y: 90}},
	}
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(100, 100).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{W: 100, H: 100}, ui.RGB(255, 255, 255), 0)
			paintAnnots(p, list, 0, 0)
		})
	}, 100, 100, 1)
	if img == nil {
		t.Fatal("Render returned nothing")
	}
	if b := img.Bounds(); b.Dx() != 100 || b.Dy() != 100 {
		t.Fatalf("rendered %v, want 100x100", b)
	}
	at := func(x, y int) color.RGBA { return img.RGBAAt(x, y) }
	if got := at(50, 10); got.R < 200 || got.G > 80 {
		t.Errorf("on the rectangle's edge = %v, want red", got)
	}
	if got := at(50, 50); got.R < 200 || got.G < 200 || got.B < 200 {
		t.Errorf("inside the rectangle = %v, want white", got)
	}
}

// TestRenderRoundedRect checks that a rectangle with rounded corners leaves
// its corners clear, and keeps its edges where they are.
func TestRenderRoundedRect(t *testing.T) {
	a := annot{tool: toolRect, color: ui.RGB(255, 0, 0), width: 4, data: cornerRadius(16), from: pt{X: 10, Y: 10}, to: pt{X: 90, Y: 90}}
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(100, 100).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(ui.Rect{W: 100, H: 100}, ui.RGB(255, 255, 255), 0)
			a.paint(p, 0, 0)
		})
	}, 100, 100, 1)
	if got := img.RGBAAt(11, 11); got.R < 200 || got.G < 200 {
		t.Errorf("the corner of a rounded rectangle = %v, want white", got)
	}
	if got := img.RGBAAt(50, 10); got.R < 200 || got.G > 80 {
		t.Errorf("the middle of the top edge = %v, want red", got)
	}
}

// TestRenderPaintsMosaic checks that a mosaic takes its pixels from the
// picture under it, in blocks.
func TestRenderPaintsMosaic(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 20, G: 120, B: 200, A: 255})
		}
	}
	blocks := pixelate(src, image.Rect(0, 0, 40, 40), 8)
	list := []annot{{
		tool: toolMosaic, width: 2, from: pt{X: 0, Y: 0}, to: pt{X: 40, Y: 40}, data: mosaicMark{bitmap: blocks},
	}}
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(40, 40).Draw(func(p *ui.Painter, r ui.Rect) {
			paintAnnots(p, list, 0, 0)
		})
	}, 40, 40, 1)
	if got := img.RGBAAt(20, 20); got.B < 150 || got.R > 90 {
		t.Errorf("mosaic pixel = %v, want the picture's blue", got)
	}
}

// TestPinSize checks that a picture shows at its own size on a Retina
// display, and follows the zoom.
func TestPinSize(t *testing.T) {
	p := &pin{img: image.NewRGBA(image.Rect(0, 0, 400, 200)), zoom: 1}
	if w, h := p.sizePts(2); w != 200 || h != 100 {
		t.Errorf("size at 2x = %dx%d, want 200x100", w, h)
	}
	p.zoom = 2
	if w, h := p.sizePts(2); w != 400 || h != 200 {
		t.Errorf("size zoomed twice = %dx%d, want 400x200", w, h)
	}
	if w, h := p.sizePts(0); w != 800 || h != 400 {
		t.Errorf("size with an unknown scale = %dx%d, want 800x400", w, h)
	}
}

// TestSnapBox checks that a box lines up with another within reach, and that
// the guide says which line it took.
func TestSnapBox(t *testing.T) {
	b := box{X: 10, Y: 10, W: 100, H: 50}
	targets := []box{{X: 116, Y: 0, W: 50, H: 100}}
	got, guides := snapBox(b, targets, snapReach)
	if got.X != 16 {
		t.Errorf("snapped to x = %v, want 16: the right edges line up at 116", got.X)
	}
	if len(guides) != 1 || !guides[0].vertical || guides[0].at != 116 {
		t.Errorf("guides = %+v, want a vertical line at 116", guides)
	}
	// Beyond reach, nothing moves.
	far := box{X: 10, Y: 10, W: 100, H: 50}
	got, guides = snapBox(far, []box{{X: 200, Y: 200, W: 5, H: 5}}, snapReach)
	if got != far || len(guides) != 0 {
		t.Errorf("a far target changed %+v to %+v with guides %+v", far, got, guides)
	}
	// A point snaps on each axis on its own.
	p, guides := snapPoint(pt{X: 103, Y: 44}, []box{{X: 100, Y: 40, W: 200, H: 100}}, snapReach)
	if p != (pt{X: 100, Y: 40}) || len(guides) != 2 {
		t.Errorf("snapPoint = %+v, %+v, want (100,40) with two guides", p, guides)
	}
}

// TestComposeAcrossDisplays checks that a selection that spans two displays
// comes out as one picture, each part from its own screen.
func TestComposeAcrossDisplays(t *testing.T) {
	left := image.NewRGBA(image.Rect(0, 0, 200, 100))
	right := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for i := range left.Pix {
		left.Pix[i] = 255
	}
	for i := 0; i < len(left.Pix); i += 4 {
		left.Pix[i+1], left.Pix[i+2] = 0, 0 // red
	}
	for i := 0; i < len(right.Pix); i += 4 {
		right.Pix[i], right.Pix[i+2] = 0, 255 // blue
	}
	shots := []screen.Shot{
		{Display: screen.Display{ID: 1, Bounds: image.Rect(0, 0, 100, 50), Scale: 2}, Image: left},
		{Display: screen.Display{ID: 2, Bounds: image.Rect(100, 0, 200, 50), Scale: 4}, Image: right},
	}
	// The selection starts on the left display, so the picture is twice the
	// points, and right of x = 100 comes from the second display, resampled.
	sel := box{X: 50, Y: 10, W: 100, H: 30}
	got := compose(sel, 2, shots)
	if got == nil {
		t.Fatal("compose returned nothing")
	}
	if b := got.Bounds(); b.Dx() != 200 || b.Dy() != 60 {
		t.Fatalf("compose = %v, want 200x60", b)
	}
	if px := got.RGBAAt(0, 0); px.R < 200 || px.B > 60 {
		t.Errorf("the first pixel = %v, want the left display's red", px)
	}
	if px := got.RGBAAt(120, 10); px.B < 200 || px.R > 60 {
		t.Errorf("a pixel right of the seam = %v, want the right display's blue", px)
	}
	// The parts of the screen no display shows stay clear.
	clear := compose(box{X: 300, Y: 0, W: 10, H: 10}, 2, shots)
	if px := clear.RGBAAt(5, 5); px.A != 0 {
		t.Errorf("a part beyond the displays = %v, want clear", px)
	}
}

// TestSelectionAcrossDisplays checks that one selection reads the same in
// the windows of two displays, with the offset of the second.
func TestSelectionAcrossDisplays(t *testing.T) {
	o := testOverlay(800, 600)
	o.shot = &screen.Shot{Display: screen.Display{Bounds: image.Rect(100, 0, 900, 600), Scale: 2}}
	o.pos = pt{X: 0, Y: 24} // the system kept it below the menu bar
	if origin := o.origin(); origin != (pt{X: 100, Y: 24}) {
		t.Fatalf("origin = %+v, want (100,24)", origin)
	}
	o.sel = box{X: 150, Y: 30, W: 200, H: 100}
	if got, want := o.toViewBox(o.sel), (box{X: 50, Y: 6, W: 200, H: 100}); got != want {
		t.Errorf("selection in the view = %+v, want %+v", got, want)
	}
	if got := o.toScreenBox(o.toViewBox(o.sel)); got != o.sel {
		t.Errorf("the selection came back as %+v, want %+v", got, o.sel)
	}
	if got, want := o.toScreen(pt{X: 0, Y: 0}), (pt{X: 100, Y: 24}); got != want {
		t.Errorf("the view's corner = %+v, want %+v", got, want)
	}
}

// TestEditorShared checks that the overlays of a capture edit one selection
// and one list of annotations.
func TestEditorShared(t *testing.T) {
	s := &session{}
	a := &overlay{sess: s, editor: &s.editor, size: image.Pt(400, 300)}
	b := &overlay{sess: s, editor: &s.editor, size: image.Pt(400, 300)}
	s.overlays = []*overlay{a, b}
	a.sel = box{X: 1, Y: 2, W: 3, H: 4}
	if b.sel != a.sel {
		t.Errorf("the second overlay sees %+v, want %+v", b.sel, a.sel)
	}
	a.annots.add(annot{tool: toolRect})
	if len(b.annots.list) != 1 {
		t.Errorf("the second overlay sees %d annotations, want 1", len(b.annots.list))
	}
}

// TestRotatedBox checks that a box turned by degrees around a point keeps
// its center and grows to hold its corners.
func TestRotatedBox(t *testing.T) {
	b := box{X: 0, Y: 0, W: 100, H: 20}
	c := b.center()
	turned := rotatedBox(b, c, 90)
	if turned.W < 19 || turned.H < 99 {
		t.Errorf("turned by 90 = %+v, want it taller than wide", turned)
	}
	if abs(turned.center().X-c.X) > 0.01 || abs(turned.center().Y-c.Y) > 0.01 {
		t.Errorf("the center moved from %+v to %+v", c, turned.center())
	}
	if got := rotated(pt{X: 10, Y: 0}, c, 0); got != (pt{X: 10, Y: 0}) {
		t.Errorf("an annotation not turned moved: %+v", got)
	}
}

// TestToolbarLayout checks that the toolbar fits its buttons, shows the
// options of the tool in effect, and names each button.
func TestToolbarLayout(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 100, Y: 100, W: 400, H: 300}
	o.tool = toolRect
	tb := o.layoutToolbar()
	if tb.panel.W <= 0 || tb.panel.H <= 0 {
		t.Fatalf("the toolbar has no size: %+v", tb.panel)
	}
	if tb.panel.Y < o.sel.maxY() {
		t.Errorf("the toolbar at %+v is not under the selection %+v", tb.panel, o.sel)
	}
	if !tb.row2 {
		t.Error("the rectangle's options row did not show")
	}
	tools := 0
	for _, it := range tb.items {
		if !tb.panel.grow(4).contains(it.b.center()) {
			t.Errorf("a button at %+v is outside the toolbar %+v", it.b, tb.panel)
		}
		if it.action == actTool {
			tools++
		}
		if it.tooltip(o.sess.app.keys()) == "" {
			t.Errorf("a button has no tooltip: %+v", it)
		}
	}
	defaultTools := 0
	for _, entry := range toolbarCatalog {
		if entry.action == actTool && entry.defaultOn {
			defaultTools++
		}
	}
	if tools != defaultTools {
		t.Errorf("the toolbar has %d tools, want %d", tools, defaultTools)
	}
	// The select tool has no options of its own.
	o.tool = toolSelect
	if other := o.layoutToolbar(); other.row2 {
		t.Error("the selection tool showed an options row")
	}
}

func TestToolbarDefaultCompact(t *testing.T) {
	o := testOverlay(1200, 800)
	o.sel = box{X: 100, Y: 100, W: 400, H: 240}
	o.tool = toolSelect
	tb := o.layoutToolbar()
	if n := len(tb.items); n < 2 {
		t.Fatalf("compact toolbar has %d buttons", n)
	} else if tb.items[n-2].action != actMore || tb.items[n-1].action != actCopy {
		t.Fatalf("compact toolbar ends with %v then %v, want More then Copy",
			tb.items[n-2].action, tb.items[n-1].action)
	}
	if tb.panel.W < 520 || tb.panel.W > 660 {
		t.Errorf("compact toolbar width = %.0f, want in [520, 660]", tb.panel.W)
	}
	hasMore := false
	hasLens := false
	for _, it := range tb.items {
		if it.action == actMore {
			hasMore = true
		}
		if it.action == actTool && it.tool == toolLens {
			hasLens = true
		}
	}
	if !hasMore || hasLens {
		t.Fatalf("compact toolbar hasMore=%v hasLens=%v, want true/false", hasMore, hasLens)
	}
	if got := len(tb.items); got != len(defaultToolbarItems())+1 {
		t.Errorf("compact toolbar has %d buttons, want %d (+More)", got, len(defaultToolbarItems())+1)
	}
	o.moreOpen = true
	expanded := o.layoutToolbar()
	if !expanded.more {
		t.Fatal("more drawer did not open")
	}
	for _, it := range expanded.items {
		if it.action == actTool && it.tool == toolLens {
			hasLens = true
		}
	}
	if !hasLens {
		t.Fatal("hidden lens tool did not appear in the more drawer")
	}

	// The primary action hangs under the corner that ended the drag, so the
	// click after a release lands on it without moving.
	o.moreOpen = false
	o.sel = box{X: 600, Y: 100, W: 400, H: 240}
	under := o.layoutToolbar()
	if last := under.items[len(under.items)-1]; abs(last.b.center().X-o.sel.maxX()) > 0.5 {
		t.Errorf("copy is centered at %.0f, want under the selection corner %.0f", last.b.center().X, o.sel.maxX())
	}
}

func TestToolbarCatalogCoversToolRow(t *testing.T) {
	var catalogTools []tool
	seen := make(map[toolbarID]bool)
	for _, entry := range toolbarCatalog {
		if seen[entry.id] {
			t.Fatalf("duplicate toolbar ID %q", entry.id)
		}
		seen[entry.id] = true
		if entry.action == actTool {
			catalogTools = append(catalogTools, entry.tool)
		}
	}
	if len(catalogTools) != len(toolRow) {
		t.Fatalf("catalog has %d tools, toolRow has %d", len(catalogTools), len(toolRow))
	}
	for i, kind := range toolRow {
		if catalogTools[i] != kind {
			t.Fatalf("tool %d mismatch: catalog %v, toolRow %v", i, catalogTools[i], kind)
		}
	}
}

func TestToolbarIconDistinct(t *testing.T) {
	used := make(map[string]toolbarID)
	for _, entry := range toolbarCatalog {
		ic := entry.icon()
		if ic < 0 || ic >= iconCount {
			t.Fatalf("%s has invalid icon %v", entry.id, ic)
		}
		raw := iconData[ic]
		if prev, exists := used[raw]; exists {
			t.Errorf("toolbar items %s and %s share the same icon path (%v)", prev, entry.id, ic)
		}
		used[raw] = entry.id
	}
	if prev, exists := used[iconData[actionIcon(actMore)]]; exists {
		t.Errorf("actMore shares icon path with %s", prev)
	}
}

func TestIconsRender(t *testing.T) {
	for i := icon(0); i < iconCount; i++ {
		img := ui.Render(func(c *ui.Context) {
			ui.Box(c).Size(24, 24).Draw(func(p *ui.Painter, r ui.Rect) {
				paintIcon(p, r, i, ui.RGB(255, 255, 255))
			})
		}, 24, 24, 1)
		ink := 0
		for y := 0; y < 24; y++ {
			for x := 0; x < 24; x++ {
				if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
					ink++
				}
			}
		}
		if ink < 6 {
			t.Errorf("icon %d rendered only %d visible pixels", i, ink)
		}
	}
}

// TestIconsParse checks that every icon is a path, and renders with ink.
func TestIconsParse(t *testing.T) {
	for i := icon(0); i < iconCount; i++ {
		path := i.path()
		if path == nil {
			t.Errorf("icon %d has no path", i)
			continue
		}
		if b := path.Bounds(); b.W <= 0 || b.H <= 0 || b.W > 30 || b.H > 30 {
			t.Errorf("icon %d is %+v, want it inside its 24x24 box", i, b)
		}
	}
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(24, 24).Draw(func(p *ui.Painter, r ui.Rect) {
			paintIcon(p, r, iconRect, ui.RGB(255, 255, 255))
		})
	}, 24, 24, 1)
	ink := 0
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
				ink++
			}
		}
	}
	if ink < 20 {
		t.Errorf("the rectangle icon drew %d pixels, want its outline", ink)
	}
}

// TestOverlayViewBuilds builds the capture window in a tester, which panics
// on elements that outlive their build: the toolbar, the hint and the root
// all come from one pass of the view.
func TestOverlayViewBuilds(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 100, Y: 100, W: 300, H: 200}
	o.tool = toolRect
	o.annots.add(annot{tool: toolRect, from: pt{X: 120, Y: 120}, to: pt{X: 200, Y: 180}, width: 3})
	ui.NewTester(o.view, 900, 700)
	if o.tb.panel.W <= 0 {
		t.Errorf("the capture window built no toolbar: %+v", o.tb.panel)
	}
	if got := len(o.tb.items); got < len(defaultToolbarItems()) {
		t.Errorf("the toolbar has %d buttons, want at least %d", got, len(defaultToolbarItems()))
	}
}
