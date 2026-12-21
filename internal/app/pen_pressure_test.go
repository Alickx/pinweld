package app

import (
	"bytes"
	"image"
	"image/color"
	"runtime"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWindowsInkBrushInput(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows Ink input")
	}
	for _, brush := range []tool{toolPen, toolMarker} {
		t.Run(brush.label(), func(t *testing.T) {
			o := testOverlay(220, 140)
			o.sel, o.tool, o.width = box{X: 10, Y: 10, W: 200, H: 120}, brush, 10
			tester := ui.NewTester(func(c *ui.Context) { ui.Box(c).Fill().HandleInput(o.input) }, 220, 140)
			tester.UsePointer(ui.PointerPen, 0)
			tester.Move(35, 65)
			if o.cur != nil {
				t.Fatal("hover began a mark")
			}
			tester.UsePointer(ui.PointerPen, 0.25)
			tester.Press(35, 65)
			tester.UsePointer(ui.PointerMouse, 0.5)
			tester.Move(48, 65)
			tester.UsePointer(ui.PointerPen, 0.5)
			tester.Move(70, 65)
			tester.UsePointer(ui.PointerPen, 1)
			tester.Move(70, 65)
			tester.UsePointer(ui.PointerPen, 0)
			tester.Release(100, 65)
			if len(o.annots.list) != 1 {
				t.Fatalf("got %d marks after lifting pen", len(o.annots.list))
			}
			mark := o.annots.list[0]
			pen, ok := mark.data.(penStroke)
			if !ok || !slices.Equal(pen.pressure, []float32{0.25, 1, 1}) ||
				!slices.Equal(mark.points(), strokePoints{{X: 35, Y: 65}, {X: 70, Y: 65}, {X: 100, Y: 65}}) {
				t.Fatalf("recorded points %v with pressure %v", mark.points(), pen.pressure)
			}
			tester.UsePointer(ui.PointerPen, 0.8)
			tester.Press(40, 65)
			tester.CancelPress()
			if o.cur != nil || o.mode != modeIdle || len(o.annots.list) != 1 {
				t.Fatal("canceled pen contact committed a second mark")
			}

			tester.UsePointer(ui.PointerMouse, 0.5)
			tester.Press(55, 65)
			tester.Release(55, 65)
			if len(o.annots.list) != 2 {
				t.Fatal("mouse input did not produce a fixed-width mark")
			}
			if _, ok := o.annots.list[1].data.(strokePoints); !ok {
				t.Fatal("mouse mark stored unexpected pressure data")
			}
		})
	}
}

func TestTabletInkOwnsCanvasContact(t *testing.T) {
	o := testOverlay(500, 350)
	o.sel, o.tool = box{X: 20, Y: 20, W: 460, H: 310}, toolPen
	o.tb.panel = box{X: 20, Y: 260, W: 300, H: 50}
	if o.beginTabletContact(pt{X: 50, Y: 275}, 0.3, false) {
		t.Fatal("pen contact on the toolbar was taken as ink")
	}
	if !o.beginTabletContact(pt{X: 50, Y: 90}, 0.3, false) {
		t.Fatal("pen could not write inside the selection with the brush active")
	}
	o.input(ui.InputEvent{Kind: ui.InputPointerDown, Pointer: ui.PointerMouse, Button: 1, X: 60, Y: 90})
	o.input(ui.InputEvent{Kind: ui.InputPointerUp, Pointer: ui.PointerMouse, X: 60, Y: 90})
	o.moveTabletInk([]tabletSample{{at: pt{X: 65, Y: 95}, pressure: 0.5}, {at: pt{X: 90, Y: 100}, pressure: 0.7}})
	o.endTabletInk(true)
	if o.tool != toolPen || o.mode != modeIdle || len(o.annots.list) != 1 {
		t.Fatalf("after writing: tool=%v mode=%v marks=%d", o.tool, o.mode, len(o.annots.list))
	}
	pen, ok := o.annots.list[0].data.(penStroke)
	if !ok || len(pen.points) != 3 || !slices.Equal(pen.pressure, []float32{0.3, 0.5, 0.7}) {
		t.Fatalf("pen stroke=%+v", pen)
	}
	if !o.beginTabletContact(pt{X: 65, Y: 110}, 0.4, false) {
		t.Fatal("the next contact could not start")
	}
	o.endTabletInk(false)
	if o.sess.tabletInk != nil || o.cur != nil || o.mode != modeIdle || len(o.annots.list) != 1 {
		t.Fatal("lost capture left a mark or retained the pen contact")
	}
	o.useTool(toolSelect)
	if o.beginTabletContact(pt{X: 50, Y: 90}, 0.3, false) {
		t.Fatal("the Select tool took an ordinary pen contact as ink")
	}
	o.input(ui.InputEvent{Kind: ui.InputPointerDown, Pointer: ui.PointerPen, X: 50, Y: 90})
	o.input(ui.InputEvent{Kind: ui.InputPointerMove, Pointer: ui.PointerPen, X: 64, Y: 90})
	o.input(ui.InputEvent{Kind: ui.InputPointerUp, Pointer: ui.PointerPen, X: 64, Y: 90})
	moved, ok := o.annots.list[0].data.(penStroke)
	if !ok || moved.points[0].X != 64 || !slices.Equal(moved.pressure, pen.pressure) {
		t.Fatalf("pen did not move the ink stroke without changing its pressure: %+v", moved)
	}
}

func TestTabletBrushHoverSkipsOnlyUnchangedCanvas(t *testing.T) {
	o := testOverlay(300, 220)
	o.sel, o.tool = box{X: 10, Y: 10, W: 280, H: 200}, toolPen
	o.tb.panel = box{X: 30, Y: 170, W: 220, H: 30}
	o.ptr, o.ptrKnown = pt{X: 80, Y: 90}, true
	if at := (pt{X: 82, Y: 91}); !o.trackTabletBrushHover(at) || o.ptr != at || o.cur != nil {
		t.Fatal("ordinary brush hover did not just update its position")
	}
	for _, at := range []pt{{X: 90, Y: 180}, {X: 10, Y: 10}, {X: 0, Y: 100}} {
		if o.trackTabletBrushHover(at) {
			t.Fatalf("the toolbar, selection handle or outside was taken as ordinary canvas hover: %v", at)
		}
	}
	o.useTool(toolSelect)
	if o.trackTabletBrushHover(pt{X: 80, Y: 90}) {
		t.Fatal("the Select tool needs normal hover routing")
	}
}

func TestTabletContactPreservesSelectionResize(t *testing.T) {
	canvas := testOverlay(300, 220)
	canvas.sel, canvas.tool = box{X: 20, Y: 20, W: 260, H: 180}, toolPen
	start := pt{X: 21, Y: 110}
	if canvas.beginTabletContact(start, 0.4, false) {
		t.Fatal("pen took the selection grip")
	}
	canvas.input(ui.InputEvent{Kind: ui.InputPointerDown, Pointer: ui.PointerPen, X: start.X, Y: start.Y})
	canvas.input(ui.InputEvent{Kind: ui.InputPointerMove, Pointer: ui.PointerPen, X: 50, Y: start.Y})
	canvas.input(ui.InputEvent{Kind: ui.InputPointerUp, Pointer: ui.PointerPen, X: 50, Y: start.Y})
	if canvas.sel.X != 50 || len(canvas.annots.list) != 0 {
		t.Fatalf("selection=%v, marks=%d", canvas.sel, len(canvas.annots.list))
	}
	canvas.sess.region = regionConstraint{width: 230, height: 180}
	if !canvas.beginTabletContact(pt{X: 51, Y: 110}, 0.4, false) {
		t.Fatal("fixed selection blocked drawing near its edge")
	}
	canvas.endTabletInk(false)
}

func TestTabletStrokeRestoresSelectedMark(t *testing.T) {
	for _, action := range []string{"cancel", "undo"} {
		t.Run(action, func(t *testing.T) {
			canvas := testOverlay(300, 220)
			canvas.sel, canvas.tool = canvas.area(), toolPen
			canvas.sess.addMark(annot{tool: toolPen, data: strokePoints{{X: 40, Y: 80}}})
			if !canvas.beginTabletContact(pt{X: 80, Y: 100}, 0.5, false) {
				t.Fatal("second pen contact rejected")
			}
			if action == "cancel" {
				canvas.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape})
			} else {
				canvas.endTabletInk(true)
				canvas.undo(false)
			}
			if len(canvas.annots.list) != 1 || canvas.annots.selected() != 0 || canvas.mode != modeIdle {
				t.Fatalf("marks=%d, selected=%d, mode=%v", len(canvas.annots.list), canvas.annots.selected(), canvas.mode)
			}
		})
	}
}

func TestTabletEraserRespectsStackingOrder(t *testing.T) {
	canvas := testBoard(900, 700)
	canvas.sess.addMark(annot{tool: toolPen, width: 4, data: strokePoints{{X: -90}, {X: 90}}})
	if !canvas.sess.insertBoardImage(solidImage(240, 180, color.RGBA{A: 255}), pt{}) {
		t.Fatal("could not cover the stroke")
	}
	center := canvas.area().center()
	canvas.useTool(toolPen)
	if !canvas.beginTabletContact(center, 0.4, true) {
		t.Fatal("temporary eraser rejected")
	}
	canvas.moveTabletInk([]tabletSample{{at: pt{X: 500, Y: 350}}})
	canvas.endTabletInk(true)
	if len(canvas.annots.list) != 2 {
		t.Fatal("temporary eraser reached through the image")
	}
	canvas.useTool(toolEraser)
	if !canvas.beginTabletContact(center, 0.4, false) {
		t.Fatal("eraser tool rejected")
	}
	canvas.moveTabletInk([]tabletSample{{at: pt{X: 500, Y: 350}}, {at: center}})
	canvas.endTabletInk(true)
	if len(canvas.annots.list) != 1 || canvas.annots.list[0].tool != toolPen {
		t.Fatal("the eraser should remove only the top image during this contact")
	}
	canvas.undo(false)
	if len(canvas.annots.list) != 2 || canvas.annots.lastAt(pt{}) != 1 {
		t.Fatal("undo did not restore the image above the stroke")
	}
}

func TestTabletEraserKeepsToolAndUndoesAsGesture(t *testing.T) {
	o := testOverlay(300, 220)
	o.sel, o.tool = box{X: 10, Y: 10, W: 280, H: 200}, toolPen
	o.annots.list = []annot{
		{tool: toolImage, from: pt{X: 60, Y: 60}, to: pt{X: 130, Y: 95}},
		{tool: toolPen, width: 4, data: strokePoints{{X: 75, Y: 60}, {X: 75, Y: 100}}},
		{tool: toolMarker, width: 4, data: strokePoints{{X: 115, Y: 60}, {X: 115, Y: 100}}},
		{tool: toolRect, from: pt{X: 145, Y: 60}, to: pt{X: 180, Y: 100}},
		{tool: toolArrow, from: pt{X: 210, Y: 78}, to: pt{X: 238, Y: 78}},
	}
	if !o.beginTabletContact(pt{X: 50, Y: 80}, 0.4, true) {
		t.Fatal("temporary eraser contact was rejected")
	}
	o.moveTabletInk([]tabletSample{{at: pt{X: 250, Y: 80}}})
	if len(o.annots.list) != 1 || o.annots.list[0].tool != toolImage {
		t.Fatal("fast eraser drag missed ink or preset shapes, or removed the image")
	}
	o.endTabletInk(true)
	if o.tool != toolPen || o.mode != modeIdle {
		t.Fatal("releasing the eraser did not return to the original tool")
	}
	o.annots.undo()
	if len(o.annots.list) != 5 || o.annots.canUndo() {
		t.Fatal("one undo did not restore all strokes erased by one contact")
	}
	o.tool = toolEraser
	if !o.beginTabletContact(pt{X: 75, Y: 80}, 0.4, false) {
		t.Fatal("a normal pen contact with the eraser shortcut selected was rejected")
	}
	o.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape})
	if len(o.annots.list) != 5 || o.tabletErase != nil || o.sess.tabletInk != nil || o.mode != modeIdle {
		t.Fatal("Escape did not restore ink erased by an unfinished contact")
	}
}

func TestPressureStrokeProjectRoundTrip(t *testing.T) {
	project := flatProject(image.NewRGBA(image.Rect(0, 0, 120, 50)), 1)
	pen := penStroke{points: strokePoints{{X: 15, Y: 25}, {X: 105, Y: 25}}, pressure: []float32{0.1, 1}}
	mark := annot{tool: toolPen, width: 20, color: ui.RGB(220, 30, 70), data: pen}
	project.marks = []annot{mark}
	rendered := project.render()
	for _, p := range []image.Point{image.Pt(20, 25), image.Pt(62, 25), image.Pt(100, 33)} {
		if rendered.RGBAAt(p.X, p.Y).A < 200 {
			t.Fatalf("expected continuous ink at %v", p)
		}
	}
	if rendered.RGBAAt(20, 33).A != 0 {
		t.Fatal("light pressure painted as wide as full pressure")
	}
	data, err := project.encode()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeProject(data)
	if err != nil {
		t.Fatal(err)
	}
	restored, ok := decoded.marks[0].data.(penStroke)
	if !ok || !slices.Equal(restored.pressure, pen.pressure) || !bytes.Equal(decoded.render().Pix, rendered.Pix) {
		t.Fatal("reopening the project changed the stroke")
	}
}

func TestPressureStrokeDashedTranslucentInk(t *testing.T) {
	project := flatProject(image.NewRGBA(image.Rect(0, 0, 130, 30)), 1)
	mark := annot{tool: toolPen, width: 12, color: ui.RGB(220, 30, 70).Alpha(0.5), dashed: true,
		data: penStroke{points: strokePoints{{X: 10, Y: 15}, {X: 120, Y: 15}}, pressure: []float32{1, 1}}}
	project.marks = []annot{mark}
	rendered := project.render()
	if got := rendered.RGBAAt(20, 15).A; got != mark.color.A {
		t.Fatalf("dash alpha = %d, want %d", got, mark.color.A)
	}
	if got := rendered.RGBAAt(58, 15).A; got != 0 {
		t.Fatalf("gap alpha = %d, want 0", got)
	}
	mark.dashed = false
	mark.data = penStroke{points: strokePoints{{X: 10, Y: 15}, {X: 40, Y: 15}, {X: 10, Y: 15}}, pressure: []float32{1, 1, 1}}
	project.marks[0] = mark
	if got := project.render().RGBAAt(40, 15).A; got != mark.color.A {
		t.Fatalf("overlap alpha = %d, want %d", got, mark.color.A)
	}
}
