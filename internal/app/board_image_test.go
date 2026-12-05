package app

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
)

// testBoard returns an overlay for an infinite whiteboard in a w×h window.
func testBoard(w, h int) *overlay {
	o := testOverlay(w, h)
	o.ready = true
	o.sess.project = newBoardProject()
	o.sess.whiteboard = true
	o.sess.sel = box{X: -boardSelSpan / 2, Y: -boardSelSpan / 2, W: boardSelSpan, H: boardSelSpan}
	o.hasSel = true
	o.sess.canvas = boardView{zoom: 1}
	o.tool = toolSelect
	return o
}

// solidImage returns a picture of one color.
func solidImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// TestBoardImageInsert checks that a picture becomes a selected object,
// scaled to fit what the window shows, on an endless board.
func TestBoardImageInsert(t *testing.T) {
	o := testBoard(900, 700)
	if !o.sess.insertBoardImage(solidImage(3200, 1600, color.RGBA{255, 0, 0, 255}), pt{X: 800, Y: 500}) {
		t.Fatal("the picture was not inserted")
	}
	if len(o.annots.list) != 1 || o.annots.list[0].tool != toolImage {
		t.Fatalf("annotations = %+v, want one picture", o.annots.list)
	}
	if o.annots.selected() != 0 || o.tool != toolSelect {
		t.Fatalf("the inserted picture is not selected by the select tool")
	}
	b := boxBetween(o.annots.list[0].from, o.annots.list[0].to)
	if abs(b.W/b.H-2) > 0.01 {
		t.Fatalf("the inserted picture is %+v, want its own 2:1 shape", b)
	}
	_, zoom := o.projectViewport()
	if b.W*zoom > 900 || b.H*zoom > 700 {
		t.Fatalf("the inserted picture is %+v at zoom %.3f, want it inside the window", b, zoom)
	}
	// The board is endless: a picture dropped far out stays where it was put.
	if far := boxBetween(pt{X: 100000, Y: 100000}, pt{X: 101000, Y: 100500}); far.empty() {
		t.Fatal("a far box came back empty")
	}
}

// TestBoardImageFitsTheView checks that a big screenshot is shrunk to the
// visible part of the board rather than put down at its full size.
func TestBoardImageFitsTheView(t *testing.T) {
	view := box{W: 800, H: 500}
	r := boardImageRect(image.Pt(4000, 2000), pt{X: 400, Y: 250}, view, 1)
	if r.W > view.W*0.82+0.01 || r.H > view.H*0.82+0.01 {
		t.Fatalf("a 4000×2000 picture took %+v, want it inside the visible %+v", r, view)
	}
	if abs(r.W/r.H-2) > 0.01 {
		t.Fatalf("the picture's shape changed to %.3f from 2", r.W/r.H)
	}
	small := boardImageRect(image.Pt(100, 50), pt{X: 400, Y: 250}, view, 1)
	if small.W != 100 || small.H != 50 {
		t.Fatalf("a small picture was resized to %+v, want its own 100×50", small)
	}
	if small != (box{X: 350, Y: 225, W: 100, H: 50}) {
		t.Fatalf("the small picture landed at %+v, want it centered at 400,250", small)
	}
}

// TestBoardImageMoves checks that a picture follows a drag on the canvas.
func TestBoardImageMoves(t *testing.T) {
	o := testBoard(900, 700)
	if !o.sess.insertBoardImage(solidImage(320, 160, color.RGBA{0, 128, 255, 255}), pt{X: 0, Y: 0}) {
		t.Fatal("the picture was not inserted")
	}
	before := o.annots.list[0]
	at := o.toView(before.center())
	o.input(ui.InputEvent{Kind: ui.InputPointerDown, X: at.X, Y: at.Y})
	if o.mode != modeMoveAnnot {
		t.Fatalf("pressing a picture began %v, want a move", o.mode)
	}
	o.input(ui.InputEvent{Kind: ui.InputPointerMove, X: at.X + 60, Y: at.Y + 40})
	o.input(ui.InputEvent{Kind: ui.InputPointerUp, X: at.X + 60, Y: at.Y + 40})

	moved := o.annots.list[0]
	_, zoom := o.projectViewport()
	if got, want := moved.center().X-before.center().X, 60/zoom; abs(got-want) > 0.01 {
		t.Fatalf("the picture moved %.2f points across, want %.2f", got, want)
	}
	if got, want := moved.center().Y-before.center().Y, 40/zoom; abs(got-want) > 0.01 {
		t.Fatalf("the picture moved %.2f points down, want %.2f", got, want)
	}
	if !o.annots.canUndo() {
		t.Fatal("moving a picture left no undo step")
	}
}

// TestBoardImageShiftResizeKeepsShape checks that a corner drag with Shift
// scales a picture instead of stretching it.
func TestBoardImageShiftResizeKeepsShape(t *testing.T) {
	o := testBoard(900, 700)
	if !o.sess.insertBoardImage(solidImage(400, 200, color.RGBA{0, 128, 255, 255}), pt{X: 0, Y: 0}) {
		t.Fatal("the picture was not inserted")
	}
	before := boxBetween(o.annots.list[0].from, o.annots.list[0].to)
	ratio := before.W / before.H
	opposite := o.toView(pt{X: before.X, Y: before.Y})
	corner := o.toView(pt{X: before.maxX(), Y: before.maxY()})

	o.input(ui.InputEvent{Kind: ui.InputPointerDown, X: corner.X, Y: corner.Y})
	if o.mode != modeResizeAnnot {
		t.Fatalf("pressing a corner began %v, want a resize", o.mode)
	}
	o.input(ui.InputEvent{Kind: ui.InputPointerMove, X: corner.X + 120, Y: corner.Y + 20, Mods: ui.Shift})
	o.input(ui.InputEvent{Kind: ui.InputPointerUp, X: corner.X + 120, Y: corner.Y + 20, Mods: ui.Shift})

	after := boxBetween(o.annots.list[0].from, o.annots.list[0].to)
	if abs(after.W/after.H-ratio) > 0.01 {
		t.Fatalf("a Shift resize took the picture to %+v, want its %.3f shape", after, ratio)
	}
	if got := o.toView(pt{X: after.X, Y: after.Y}); dist(got, opposite) > 0.5 {
		t.Fatalf("the opposite corner moved from %+v to %+v", opposite, got)
	}
	if after.W <= before.W {
		t.Fatalf("the picture did not grow: %+v, was %+v", after, before)
	}
}

// TestBoardImageEdgeResize checks that a picture resizes from the middle of
// an edge, not only from a corner.
func TestBoardImageEdgeResize(t *testing.T) {
	o := testBoard(900, 700)
	if !o.sess.insertBoardImage(solidImage(400, 200, color.RGBA{0, 128, 255, 255}), pt{X: 0, Y: 0}) {
		t.Fatal("the picture was not inserted")
	}
	before := boxBetween(o.annots.list[0].from, o.annots.list[0].to)
	right := o.toView(pt{X: before.maxX(), Y: before.center().Y})
	o.input(ui.InputEvent{Kind: ui.InputPointerDown, X: right.X, Y: right.Y})
	if o.mode != modeResizeAnnot {
		t.Fatalf("pressing an edge began %v, want a resize", o.mode)
	}
	o.input(ui.InputEvent{Kind: ui.InputPointerMove, X: right.X + 80, Y: right.Y})
	o.input(ui.InputEvent{Kind: ui.InputPointerUp, X: right.X + 80, Y: right.Y})
	after := boxBetween(o.annots.list[0].from, o.annots.list[0].to)
	_, zoom := o.projectViewport()
	if abs((after.W-before.W)-80/zoom) > 0.5 {
		t.Fatalf("an edge drag changed width by %.2f, want %.2f", after.W-before.W, 80/zoom)
	}
	if abs(after.H-before.H) > 0.5 {
		t.Fatalf("an edge drag changed height from %.1f to %.1f", before.H, after.H)
	}
}

// TestBoardGripsHaveEdges checks that a box tool exposes eight grips.
func TestBoardGripsHaveEdges(t *testing.T) {
	mark := annot{tool: toolImage, from: pt{X: 10, Y: 10}, to: pt{X: 110, Y: 60},
		data: imageMark{pixels: solidImage(100, 50, color.RGBA{0, 0, 0, 255})}}
	if got := len(shapeGrips(mark)); got != 8 {
		t.Fatalf("a picture has %d grips, want 8", got)
	}
}

// TestBoardImageRenders checks that a picture is part of what the board
// exports, at the box it covers.
func TestBoardImageRenders(t *testing.T) {
	project := &captureProject{base: image.NewRGBA(image.Rect(0, 0, 200, 100)),
		size: box{W: 200, H: 100}, scale: 1,
		Background: &boardBackground{Pattern: boardPlain, Theme: boardWhite}}
	project.marks = []annot{{tool: toolImage, from: pt{X: 20, Y: 10}, to: pt{X: 120, Y: 60},
		data: imageMark{pixels: solidImage(100, 100, color.RGBA{255, 0, 0, 255})}}}
	img := project.render()
	if c := img.RGBAAt(70, 35); c.R < 250 || c.G > 5 || c.B > 5 {
		t.Fatalf("the middle of the picture is %v, want red", c)
	}
	if c := img.RGBAAt(180, 90); c.R < 250 || c.G < 250 || c.B < 250 {
		t.Fatalf("the part beside the picture is %v, want the white paper", c)
	}
}

// TestBoardProjectKeepsImages checks that a board saved to a project file
// brings its pictures back.
func TestBoardProjectKeepsImages(t *testing.T) {
	project := &captureProject{base: image.NewRGBA(image.Rect(0, 0, 120, 80)),
		size: box{W: 120, H: 80}, scale: 1}
	project.marks = []annot{{tool: toolImage, from: pt{X: 10, Y: 10}, to: pt{X: 70, Y: 50},
		data: imageMark{pixels: solidImage(60, 40, color.RGBA{0, 200, 0, 255})}}}
	data, err := project.encode()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := decodeProject(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.marks) != 1 || loaded.marks[0].tool != toolImage {
		t.Fatalf("loaded marks = %+v, want one picture", loaded.marks)
	}
	pixels := loaded.marks[0].image().pixels
	if pixels == nil || pixels.Bounds().Dx() != 60 || pixels.Bounds().Dy() != 40 {
		t.Fatalf("loaded picture = %v, want 60×40", pixels)
	}
	if c := pixels.RGBAAt(30, 20); c.G < 190 || c.R > 10 {
		t.Fatalf("loaded picture color = %v, want green", c)
	}
}

// TestBoardZoomKeepsThePointUnderThePointer checks that zooming keeps what
// the pointer is on where it is.
func TestBoardZoomKeepsThePointUnderThePointer(t *testing.T) {
	o := testBoard(900, 700)
	at := pt{X: 430, Y: 300}
	before := o.toScreen(at)
	o.sess.zoomBoardAt(o, at, 2)
	after := o.toScreen(at)
	if dist(before, after) > 0.01 {
		t.Fatalf("the point under the pointer moved from %+v to %+v", before, after)
	}
	if o.sess.boardZoom() <= 1 || o.sess.boardZoom() > 2.001 {
		t.Fatalf("zoom = %.3f, want about 2", o.sess.boardZoom())
	}
}

// TestBoardPanAndReveal checks that a board pans freely, that drifting away
// from content is noticed, and that one click comes back to it.
func TestBoardPanAndReveal(t *testing.T) {
	o := testBoard(900, 700)
	o.sess.addMark(annot{tool: toolRect, from: pt{X: -50, Y: -40}, to: pt{X: 50, Y: 40}})
	if o.boardAwayFromContent() {
		t.Fatal("a board on its content is reported away from it")
	}
	o.sess.panBoardBy(o, 5000, 5000)
	if !o.boardAwayFromContent() {
		t.Fatal("a board panned far away is not reported away")
	}
	o.sess.revealContent(o)
	if !o.boardVisibleCanvas().contains(o.sess.boardContentBounds().center()) {
		t.Fatalf("reveal left the content at %+v off the view %+v", o.sess.boardContentBounds(), o.boardVisibleCanvas())
	}
	o.sess.fitBoard()
	if o.boardAwayFromContent() {
		t.Fatal("fit left the content off the view")
	}
}

// TestBoardExportUsesContentBounds checks that copying or saving an endless
// board frames the whole content with a margin, wherever it sits.
func TestBoardExportUsesContentBounds(t *testing.T) {
	o := testBoard(900, 700)
	o.sess.addMark(annot{tool: toolRect, from: pt{X: 4000, Y: 3000}, to: pt{X: 4200, Y: 3120}})
	job := o.sess.renderJob()
	if job == nil {
		t.Fatal("the board made no render job")
	}
	if want := o.sess.boardContentBounds().grow(boardExportMargin); job.sel != want {
		t.Fatalf("the export box is %+v, want the content plus the margin %+v", job.sel, want)
	}
	if img := job.render(); img == nil {
		t.Fatal("the board exported nothing")
	}
}

// TestBoardImageOrder checks that annotations can be brought forward and
// sent back without losing one.
func TestBoardImageOrder(t *testing.T) {
	list := []annot{{tool: toolRect}, {tool: toolImage}, {tool: toolText}}
	got := movedAnnot(list, 1, 2)
	if len(got) != 3 || got[2].tool != toolImage || got[1].tool != toolText {
		t.Fatalf("moving the middle to the top gave %+v", got)
	}
	got = movedAnnot(list, 2, 0)
	if len(got) != 3 || got[0].tool != toolText || got[1].tool != toolRect {
		t.Fatalf("moving the top to the back gave %+v", got)
	}
}

// TestToolbarBoardActionsOnlyOnAWhiteboard checks that inserting and fitting
// pictures appear on a board and not on an ordinary screenshot.
func TestToolbarBoardActionsOnlyOnAWhiteboard(t *testing.T) {
	o := testBoard(1000, 700)
	tb := o.layoutToolbar()
	hasImage, hasFit := false, false
	for _, it := range tb.items {
		switch it.action {
		case actInsertImage:
			hasImage = true
		case actFitBoard:
			hasFit = true
		}
	}
	if !hasImage || !hasFit {
		t.Fatalf("board toolbar image=%v fit=%v, want both", hasImage, hasFit)
	}

	plain := testOverlay(1000, 700)
	plain.sel, plain.hasSel = box{W: 600, H: 400}, true
	for _, it := range plain.layoutToolbar().items {
		if it.action == actInsertImage || it.action == actFitBoard {
			t.Fatalf("a screenshot toolbar exposed the board action %v", it.action)
		}
	}
}

// TestBoardBackgroundRoundTrip checks that a board's paper is saved with it.
func TestBoardBackgroundRoundTrip(t *testing.T) {
	project := newBoardProject()
	project.Background.Theme, project.Background.Pattern = boardWarm, boardDots
	data, err := project.encode()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := decodeProject(data)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Background == nil || loaded.Background.Theme != boardWarm || loaded.Background.Pattern != boardDots {
		t.Fatalf("background = %+v, want warm dots", loaded.Background)
	}
}

// TestBoardBackgroundRenders checks that the paper is part of what the board
// exports.
func TestBoardBackgroundRenders(t *testing.T) {
	project := &captureProject{base: image.NewRGBA(image.Rect(0, 0, 40, 40)),
		size: box{W: 40, H: 40}, scale: 1,
		Background: &boardBackground{Pattern: boardPlain, Theme: boardWarm}}
	img := project.render()
	c := img.RGBAAt(5, 5)
	if c.R < 230 || c.R > 250 || c.G < 225 || c.B > 220 {
		t.Fatalf("the board's corner is %v, want the warm paper", c)
	}
}

// TestBoardExportKeepsBackground checks that copying or saving a board
// keeps its paper, not just the annotations.
func TestBoardExportKeepsBackground(t *testing.T) {
	o := testBoard(900, 700)
	o.sess.project.Background = &boardBackground{Pattern: boardPlain, Theme: boardWarm}
	o.sess.addMark(annot{tool: toolRect, from: pt{X: -40, Y: -40}, to: pt{X: 40, Y: 40}})
	job := o.sess.renderJob()
	if job == nil {
		t.Fatal("the board made no render job")
	}
	c := job.render().RGBAAt(2, 2)
	if c.R < 230 || c.G < 225 || c.B > 220 {
		t.Fatalf("the exported board corner is %v, want the warm paper", c)
	}
}

// TestBoardStylePanel checks that the background controls choose a pattern
// and a paper color.
func TestBoardStylePanel(t *testing.T) {
	o := testBoard(960, 700)
	o.boardStyleOpen = true
	tester := ui.NewTester(o.view, 960, 700)
	tester.Frame()
	if err := tester.Click("护眼黄"); err != nil {
		t.Fatal(err)
	}
	if o.sess.project.Background.Theme != boardWarm {
		t.Fatalf("theme = %v, want warm", o.sess.project.Background.Theme)
	}
	if err := tester.Click("点阵"); err != nil {
		t.Fatal(err)
	}
	if o.sess.project.Background.Pattern != boardDots {
		t.Fatalf("pattern = %v, want dots", o.sess.project.Background.Pattern)
	}
}

// TestNewBoardDefaults checks the endless board a user gets without filling
// anything in: a white grid that draws on demand.
func TestNewBoardDefaults(t *testing.T) {
	project := newBoardProject()
	if project.Background == nil || project.Background.Pattern != boardGrid || project.Background.Theme != boardWhite {
		t.Fatalf("new board background = %+v, want a white grid", project.Background)
	}
}

// TestBoardToolbarIsFixedAtTheTop checks that a board's toolbar keeps one
// place instead of following the selection around the canvas.
func TestBoardToolbarIsFixedAtTheTop(t *testing.T) {
	o := testBoard(1000, 700)
	tb := o.layoutToolbar()
	if tb.panel.W <= 0 {
		t.Fatal("the board toolbar is empty")
	}
	if tb.panel.Y != tbMargin {
		t.Fatalf("the board toolbar sits at y %.0f, want the top margin %d", tb.panel.Y, tbMargin)
	}
	if abs(tb.panel.center().X-o.area().W/2) > 1 {
		t.Fatalf("the board toolbar is centered at %.1f, want the window at %.1f", tb.panel.center().X, o.area().W/2)
	}
}

// TestBoxEdgeResize checks that a box's edge grip resizes that side alone.
func TestBoxEdgeResize(t *testing.T) {
	m := annot{tool: toolRect, width: 2, from: pt{X: 0, Y: 0}, to: pt{X: 100, Y: 50}}
	if g := shapeGrips(m); len(g) != 8 {
		t.Fatalf("a rectangle has %d grips, want 8", len(g))
	}
	// Grip 3 is the middle of the right edge.
	next := reshape(m, 3, pt{X: 140, Y: 25})
	b := boxBetween(next.from, next.to)
	if b.W != 140 || b.H != 50 || b.X != 0 || b.Y != 0 {
		t.Fatalf("an edge resize gave %+v, want width 140 and the rest unchanged", b)
	}
	// Grip 1 is the middle of the top edge.
	next = reshape(m, 1, pt{X: 50, Y: -30})
	b = boxBetween(next.from, next.to)
	if b.H != 80 || b.W != 100 {
		t.Fatalf("a top edge resize gave %+v, want height 80", b)
	}
}
