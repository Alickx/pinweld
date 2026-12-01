package app

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/ax"
	"pinweld/internal/screen"
)

// gradientShot is a frozen display whose pixels change with their place, so
// that a mosaic baked from it has something to show.
func gradientShot(w, h int) *screen.Shot {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8(x ^ y), A: 255})
		}
	}
	return &screen.Shot{
		Display: screen.Display{Bounds: image.Rect(0, 0, w, h), Scale: 1},
		Image:   img,
	}
}

// TestDrawStroke walks the pointer press, drag and release that draws an
// annotation, and checks that what was drawn lands in the list.
func TestDrawStroke(t *testing.T) {
	t.Run("rect", func(t *testing.T) {
		o := testOverlay(400, 300)
		o.sel = box{X: 50, Y: 50, W: 200, H: 150}
		o.hasSel = true
		o.tool = toolRect
		o.ptr = pt{X: 80, Y: 80}
		o.sess.press(o, ui.InputEvent{})
		if o.mode != modeDraw || o.cur == nil {
			t.Fatalf("press started mode %v with %v", o.mode, o.cur)
		}
		o.ptr = pt{X: 200, Y: 180}
		o.sess.dragging(o)
		o.sess.release(o)
		if o.mode != modeIdle || o.cur != nil || len(o.annots.list) != 1 {
			t.Fatalf("after release: mode %v, cur %v, %d annotations", o.mode, o.cur, len(o.annots.list))
		}
		a := o.annots.list[0]
		if a.tool != toolRect || a.from != (pt{X: 80, Y: 80}) || a.to != (pt{X: 200, Y: 180}) {
			t.Errorf("rectangle = %+v", a)
		}
	})

	t.Run("pen", func(t *testing.T) {
		o := testOverlay(400, 300)
		o.sel = box{X: 50, Y: 50, W: 200, H: 150}
		o.hasSel = true
		o.tool = toolPen
		o.ptr = pt{X: 60, Y: 70}
		o.sess.press(o, ui.InputEvent{})
		for _, p := range []pt{{X: 80, Y: 90}, {X: 100, Y: 110}} {
			o.ptr = p
			o.sess.dragging(o)
		}
		o.sess.release(o)
		if len(o.annots.list) != 1 {
			t.Fatalf("%d annotations after a stroke, want 1", len(o.annots.list))
		}
		if got := len(o.annots.list[0].points()); got < 3 {
			t.Errorf("stroke = %d points, want at least 3", got)
		}
	})

	t.Run("mosaic", func(t *testing.T) {
		o := testOverlay(400, 300)
		o.shot = gradientShot(400, 300)
		o.sel = box{X: 40, Y: 40, W: 200, H: 160}
		o.hasSel = true
		o.tool = toolMosaic
		o.ptr = pt{X: 60, Y: 60}
		o.sess.press(o, ui.InputEvent{})
		o.ptr = pt{X: 120, Y: 110}
		o.sess.dragging(o)
		o.sess.release(o)
		if len(o.annots.list) != 1 {
			t.Fatalf("%d annotations after a mosaic, want 1", len(o.annots.list))
		}
		if o.annots.list[0].mosaic().bitmap == nil {
			t.Error("the mosaic was not baked")
		}
	})
}

// TestKeyRoutes checks the keys a capture answers: the tools, undo and redo,
// selecting all, and Escape going back a step.
func TestKeyRoutes(t *testing.T) {
	o := testOverlay(400, 300)
	o.hasSel = true
	o.sel = box{X: 20, Y: 30, W: 100, H: 60}

	o.sess.key(o, ui.InputEvent{Key: ui.KeyR})
	if o.tool != toolRect {
		t.Errorf("R picked %v, want the rectangle", o.tool)
	}
	o.sess.key(o, ui.InputEvent{Key: ui.KeyM})
	if o.tool != toolMosaic {
		t.Errorf("M picked %v, want the mosaic", o.tool)
	}

	o.annots.add(annot{tool: toolRect})
	o.sess.key(o, ui.InputEvent{Key: ui.KeyZ, Mods: ui.Cmd})
	if len(o.annots.list) != 0 {
		t.Errorf("Command-Z left %d annotations", len(o.annots.list))
	}
	o.sess.key(o, ui.InputEvent{Key: ui.KeyZ, Mods: ui.Cmd | ui.Shift})
	if len(o.annots.list) != 1 {
		t.Errorf("Shift-Command-Z brought back %d annotations, want 1", len(o.annots.list))
	}

	o.sess.key(o, ui.InputEvent{Key: ui.KeyDelete})
	if len(o.annots.list) != 1 {
		t.Errorf("Delete without a selected annotation left %d annotations", len(o.annots.list))
	}

	o.sess.key(o, ui.InputEvent{Key: ui.KeyA, Mods: ui.Cmd})
	if got, want := o.sel, o.viewArea(); got != want || !o.hasSel {
		t.Errorf("Command-A selected %+v (there %v), want %+v", got, o.hasSel, want)
	}

	o.tool = toolArrow
	o.sess.key(o, ui.InputEvent{Key: ui.KeyEscape})
	if o.tool != toolSelect {
		t.Errorf("Escape left the tool %v, want the selection tool", o.tool)
	}
	if !o.hasSel {
		t.Error("Escape with the selection tool took the selection away")
	}
}

// TestToolbarActs checks that a press on the toolbar reaches its buttons,
// and what the actions behind them do.
func TestToolbarActs(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 100, Y: 100, W: 400, H: 300}
	o.hasSel = true
	o.tool = toolSelect
	o.tb = o.layoutToolbar()

	button := func(t *testing.T, action tbAction, wantTool tool) {
		t.Helper()
		for _, it := range o.tb.items {
			if it.action == action && (action != actTool || it.tool == wantTool) {
				c := it.b.center()
				panel := o.tb.panel
				ev := ui.InputEvent{
					Kind: ui.InputPointerDown,
					X:    c.X - panel.X,
					Y:    c.Y - panel.Y,
				}
				if !o.toolbarInput(ev) {
					t.Fatalf("the toolbar ignored a press on %v", action)
				}
				return
			}
		}
		t.Fatalf("the toolbar has no %v button", action)
	}

	button(t, actTool, toolMosaic)
	if o.tool != toolMosaic {
		t.Errorf("the mosaic button picked %v", o.tool)
	}

	o.annots.add(annot{tool: toolRect})
	o.act(tbItem{action: actUndo, enabled: true})
	if len(o.annots.list) != 0 {
		t.Errorf("undo left %d annotations", len(o.annots.list))
	}
	o.act(tbItem{action: actRedo, enabled: true})
	if len(o.annots.list) != 1 {
		t.Errorf("redo brought back %d annotations, want 1", len(o.annots.list))
	}
}

// TestOverlayInputWiring drives the overlay through the view's input path,
// as a pointer would: a drag makes a selection, and Escape drops it.
func TestOverlayInputWiring(t *testing.T) {
	o := testOverlay(900, 700)
	o.hasSel = false
	tester := ui.NewTester(o.view, 900, 700)

	tester.Press(100, 100)
	tester.Move(300, 250)
	if !o.tb.panel.empty() {
		t.Fatal("toolbar appeared before release")
	}
	tester.Release(300, 250)
	if !o.hasSel {
		t.Fatal("a drag left no selection")
	}
	if got, want := o.sel, (box{X: 100, Y: 100, W: 200, H: 150}); got != want {
		t.Errorf("the drag selected %+v, want %+v", got, want)
	}
	if _, ok := tester.AccessByRole(ui.RoleGroup, "截图工具栏"); !ok || o.tb.panel.empty() {
		t.Fatal("toolbar missing from the release frame")
	}

	tester.Key(0, ui.KeyEscape)
	if o.hasSel || !o.sel.empty() {
		t.Errorf("Escape left selection %+v (there %v)", o.sel, o.hasSel)
	}
	if _, ok := tester.AccessByRole(ui.RoleGroup, "截图工具栏"); ok {
		t.Fatal("toolbar still visible after clearing the selection")
	}
}

func TestToolbarNarrowAndEdgeLayout(t *testing.T) {
	for _, width := range []int{320, 490, 900} {
		o := testOverlay(width, 620)
		for _, top := range []float32{40, 430} {
			o.sel = box{X: float32(width - 160), Y: top, W: 142, H: 110}
			o.tool = toolSelect
			o.moreOpen = false
			main := o.layoutToolbar()
			o.tool = toolRect
			withOptions := o.layoutToolbar()
			if main.panel.empty() || withOptions.panel.empty() || !withOptions.row2 {
				t.Fatalf("missing dock or options for width %d", width)
			}
			if main.items[0].b != withOptions.items[0].b {
				t.Errorf("tool buttons jumped when opening options: width %d, y %.0f", width, top)
			}
			if withOptions.panel.intersected(o.area().inset(tbMargin)) != withOptions.panel {
				t.Errorf("dock escaped the screen: %+v", withOptions.panel)
			}
			for index, item := range withOptions.items {
				if item.b.intersected(withOptions.panel) != item.b || withOptions.hit(item.b.center()) != index {
					t.Errorf("button %d out of reach at width %d: %+v", index, width, item.b)
				}
				if item.numeric != numNone {
					rects := numericItemRects(item.b)
					if rects.trackHit.intersected(item.b) != rects.trackHit || rects.readout.intersected(item.b) != rects.readout {
						t.Errorf("numeric sub-rects escaped item at width %d: item=%+v track=%+v readout=%+v", width, item.b, rects.trackHit, rects.readout)
					}
				}
			}
			o.moreOpen = true
			withDrawer := o.layoutToolbar()
			if withDrawer.panel.empty() {
				t.Fatalf("drawer layout returned empty panel at width %d, y %.0f", width, top)
			}
			if main.items[0].b.X != withDrawer.items[0].b.X {
				t.Errorf("main button X jumped when opening drawer: width %d, y %.0f: %+v vs %+v", width, top, main.items[0].b, withDrawer.items[0].b)
			}
			if withDrawer.panel.intersected(o.area().inset(tbMargin)) != withDrawer.panel {
				t.Errorf("drawer dock escaped the screen at width %d, y %.0f: %+v", width, top, withDrawer.panel)
			}
			for index, item := range withDrawer.items {
				if item.b.intersected(withDrawer.panel) != item.b || withDrawer.hit(item.b.center()) != index {
					t.Errorf("drawer button %d out of reach at width %d: %+v", index, width, item.b)
				}
			}
		}
	}
}

func TestToolbarMoreOpensAndPicksHiddenTool(t *testing.T) {
	o := testOverlay(1000, 700)
	o.sel = box{X: 120, Y: 100, W: 420, H: 240}
	o.hasSel = true
	o.tool = toolSelect
	tester := ui.NewTester(o.view, 1000, 700)

	clickToolbar := func(match func(tbItem) bool, desc string) {
		t.Helper()
		for _, it := range o.tb.items {
			if match(it) {
				c := it.b.center()
				tester.Move(c.X, c.Y)
				tester.Press(c.X, c.Y)
				tester.Release(c.X, c.Y)
				return
			}
		}
		t.Fatalf("%s not found in toolbar", desc)
	}

	clickToolbar(func(it tbItem) bool { return it.action == actMore }, "more button")
	if !o.moreOpen || !o.tb.more {
		t.Fatalf("clicking more did not open drawer: moreOpen=%v layout.more=%v", o.moreOpen, o.tb.more)
	}
	clickToolbar(func(it tbItem) bool { return it.action == actTool && it.tool == toolLens }, "lens tool in drawer")
	if o.tool != toolLens || o.moreOpen {
		t.Fatalf("picking lens from drawer gave tool=%v moreOpen=%v", o.tool, o.moreOpen)
	}
	if !o.tb.row2 {
		t.Fatal("surfaced hidden lens tool did not show options row")
	}
	surfaced := false
	for _, it := range o.tb.items {
		if it.action == actTool && it.tool == toolLens && it.active {
			surfaced = true
		}
	}
	if !surfaced {
		t.Fatal("active hidden lens tool did not temporarily surface on main row")
	}

	// Opening the drawer and pressing Escape closes only the drawer, keeping the active tool.
	clickToolbar(func(it tbItem) bool { return it.action == actMore }, "more button again")
	if !o.moreOpen {
		t.Fatal("more drawer did not reopen")
	}
	tester.Key(0, ui.KeyEscape)
	if o.moreOpen || o.tool != toolLens {
		t.Fatalf("Escape should close drawer first: moreOpen=%v tool=%v", o.moreOpen, o.tool)
	}
}

func TestHiddenToolShortcutSurfaces(t *testing.T) {
	o := testOverlay(1000, 700)
	o.sel = box{X: 120, Y: 100, W: 420, H: 240}
	o.hasSel = true
	o.tool = toolSelect
	tester := ui.NewTester(o.view, 1000, 700)

	tester.Key(0, ui.KeyG)
	if o.tool != toolBlur || !o.tb.row2 {
		t.Fatalf("G shortcut gave tool=%v row2=%v", o.tool, o.tb.row2)
	}
	foundBlur := false
	for _, it := range o.tb.items {
		if it.action == actTool && it.tool == toolBlur && it.active {
			foundBlur = true
		}
	}
	if !foundBlur {
		t.Fatal("hidden blur tool selected by shortcut did not surface on main row")
	}
	tester.Key(0, ui.KeyR)
	if o.tool != toolRect {
		t.Fatalf("R shortcut gave tool=%v", o.tool)
	}
	for _, it := range o.tb.items {
		if it.action == actTool && it.tool == toolBlur {
			t.Fatal("hidden blur tool stayed on main row after switching to rect")
		}
	}
}

// TestRedactionKeepsAnnotationsEditable checks that a capture already carrying
// a privacy mask still takes the other tools: the mask is final for the
// pixels, not for the annotations drawn over them.
func TestRedactionKeepsAnnotationsEditable(t *testing.T) {
	o := testOverlay(1000, 700)
	o.sel = box{X: 120, Y: 100, W: 420, H: 240}
	o.hasSel = true
	o.annots.add(annot{tool: toolRedact, from: pt{X: 140, Y: 120}, to: pt{X: 240, Y: 160}})

	for _, it := range o.layoutToolbar().items {
		if it.action == actTool && !it.enabled {
			t.Fatalf("tool %v is disabled after a redaction", it.tool.label())
		}
	}

	o.sess.key(o, ui.InputEvent{Key: ui.KeyT})
	if o.tool != toolText {
		t.Fatalf("T after a redaction picked %v, want the text tool", o.tool)
	}

	o.tool = toolRect
	o.ptr = pt{X: 300, Y: 200}
	o.sess.press(o, ui.InputEvent{})
	o.ptr = pt{X: 400, Y: 300}
	o.sess.dragging(o)
	o.sess.release(o)
	if len(o.annots.list) != 2 || o.annots.list[1].tool != toolRect {
		t.Fatalf("drawing over a redaction left %+v", o.annots.list)
	}

	// Select mode finds what was drawn after the mask as well as the mask.
	o.tool = toolSelect
	o.annots.selectAt(-1)
	o.ptr = pt{X: 395, Y: 295}
	o.sess.press(o, ui.InputEvent{})
	if got := o.annots.selected(); got != 1 {
		t.Fatalf("select picked %d, want the rectangle drawn after the redaction", got)
	}
}

func TestToolbarPinnedContext(t *testing.T) {
	o := testOverlay(1000, 700)
	o.sel = box{X: 120, Y: 100, W: 420, H: 240}
	o.hasSel = true
	o.sess.pinned = &pin{}
	o.moreOpen = true
	tb := o.layoutToolbar()

	hasApply := false
	for _, it := range tb.items {
		if it.action == actApplyProject {
			hasApply = true
		}
		if it.action == actCopy || it.action == actPin || it.action == actSave || it.action == actScroll || it.action == actDimensions {
			t.Errorf("pinned editor toolbar should not expose %v", it.action)
		}
	}
	if !hasApply {
		t.Fatal("pinned editor toolbar missing actApplyProject")
	}
}

func TestToolbarWhiteboardContext(t *testing.T) {
	o := testOverlay(1000, 700)
	o.sel = box{X: 120, Y: 100, W: 420, H: 240}
	o.hasSel = true
	o.sess.project = &captureProject{}
	o.moreOpen = true
	tb := o.layoutToolbar()

	hasCopy := false
	for _, it := range tb.items {
		if it.action == actCopy {
			hasCopy = true
		}
		if it.action == actDimensions || it.action == actScroll {
			t.Errorf("whiteboard toolbar should not expose %v", it.action)
		}
	}
	if !hasCopy {
		t.Fatal("whiteboard toolbar missing actCopy")
	}
}

func TestToolbarIconSheetTransparency(t *testing.T) {
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, rect ui.Rect) {
			p.Fill(rect, ui.RGB(31, 34, 42), 0)
			paintToolbarIcon(p, rect, iconClose, ui.RGB(255, 255, 255))
		})
	}, 20, 20, 2)
	if corner, center := img.RGBAAt(2, 2), img.RGBAAt(20, 20); corner.R != 31 || center.R < 180 {
		t.Fatalf("icon on dark background: corner %+v, center %+v", corner, center)
	}
}

func TestDeleteSelectedAnnotation(t *testing.T) {
	o := testOverlay(900, 700)
	o.ready = true
	o.sel = box{X: 50, Y: 50, W: 550, H: 400}
	first := annot{tool: toolRect, from: pt{X: 110, Y: 110}, to: pt{X: 220, Y: 200}, width: 2}
	last := annot{tool: toolEllipse, from: pt{X: 300, Y: 200}, to: pt{X: 400, Y: 320}, width: 2}
	o.annots.add(first)
	o.annots.add(last)
	tester := ui.NewTester(o.view, 900, 700)
	tester.Press(150, 110)
	tester.Release(150, 110)
	if selected := o.annots.selected(); selected != 0 || len(o.annots.past) != 2 {
		t.Fatalf("click selected %d and left %d undo entries", selected, len(o.annots.past))
	}
	tester.Key(0, ui.KeyDelete)
	if list := o.annots.list; len(list) != 1 || list[0].tool != toolEllipse {
		t.Fatalf("Delete removed the wrong annotation: %+v", list)
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	if list := o.annots.list; len(list) != 2 || list[0].tool != toolRect || o.annots.selected() != 0 {
		t.Fatalf("undo did not restore the selected rectangle: %+v", list)
	}
	tester.Key(0, ui.KeyEscape)
	tester.Key(0, ui.KeyBackspace)
	if len(o.annots.list) != 2 || o.annots.selected() >= 0 || !o.hasSel {
		t.Fatal("Escape should deselect the annotation and Backspace should leave both marks")
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if len(o.annots.list) != 1 || o.annots.list[0].tool != toolEllipse {
		t.Fatal("redo did not remove only the rectangle")
	}
}

func TestCaptureEditCommands(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 50, Y: 50, W: 550, H: 400}
	o.annots.add(annot{tool: toolPen})
	o.annots.add(annot{tool: toolRect})
	tester := ui.NewTester(o.view, 900, 700)
	tester.Command("undo")
	if list := o.annots.list; len(list) != 1 || list[0].tool != toolPen {
		t.Fatalf("Edit > Undo should remove only the last mark: %+v", list)
	}
	tester.Command("redo")
	if list := o.annots.list; len(list) != 2 || list[1].tool != toolRect {
		t.Fatalf("Edit > Redo did not restore the last mark: %+v", list)
	}

	tester.Key(0, ui.KeyT)
	tester.Press(150, 150)
	tester.Release(150, 150)
	if o.text != nil || o.mode != modeIdle {
		t.Fatal("a click opened the text editor without drawing a box")
	}
	tester.Press(150, 150)
	tester.Move(320, 210)
	if o.text != nil || o.mode != modeDraw {
		t.Fatal("the text editor opened before completing the box")
	}
	tester.Release(320, 210)
	if o.text == nil {
		t.Fatal("text tool did not open the editor")
	}
	tester.Type("caption")
	tester.Command("undo")
	if o.text.value != "" || len(o.annots.list) != 2 {
		t.Fatalf("undo while typing should affect only the text: %q, %d marks", o.text.value, len(o.annots.list))
	}
	tester.Command("redo")
	if o.text.value != "caption" || len(o.annots.list) != 2 {
		t.Fatalf("redo while typing should affect only the text: %q, %d marks", o.text.value, len(o.annots.list))
	}
}

func TestOverlayToolCursor(t *testing.T) {
	o := testOverlay(900, 700)
	o.hasSel = false
	tester := ui.NewTester(o.view, 900, 700)
	check := func(stage string, want ui.Cursor) {
		t.Helper()
		if got := tester.Cursor(); got != want {
			t.Errorf("%s: cursor = %v, want %v", stage, got, want)
		}
	}

	tester.Move(100, 100)
	check("picking with painted guides", ui.CursorCrosshair)
	tester.Press(100, 100)
	tester.Move(550, 400)
	check("dragging the initial selection", ui.CursorCrosshair)
	tester.Release(550, 400)
	tester.Move(250, 220)
	check("moving a selection", ui.CursorMove)

	o.tb = o.layoutToolbar()
	for _, item := range o.tb.items {
		if item.action == actTool && item.tool == toolPen {
			center := item.b.center()
			tester.Move(center.X, center.Y)
			check("toolbar", ui.CursorDefault)
			tester.Press(center.X, center.Y)
			tester.Release(center.X, center.Y)
			break
		}
	}
	if o.tool != toolPen {
		t.Fatal("toolbar did not select the pen")
	}
	tester.Move(160, 150)
	check("pen enters selection", ui.CursorCrosshair)
	tester.Press(160, 150)
	tester.Move(230, 200)
	check("pen drag", ui.CursorCrosshair)
	tester.Release(230, 200)
	tester.Key(0, ui.KeyE)
	check("eraser", ui.CursorCrosshair)
	tester.Key(0, ui.KeyT)
	check("text tool", ui.CursorCrosshair)
	tester.Move(550-1, 250)
	check("selection side handle", ui.CursorResizeEW)
}

func TestCursorOverOverlappingWindows(t *testing.T) {
	o := testOverlay(900, 700)
	o.hasSel = false
	o.sess.wins = []screen.Window{
		{PID: -1, Bounds: image.Rect(20, 20, 460, 390), Alpha: 1},
		{PID: -1, Bounds: image.Rect(260, 100, 670, 330), Alpha: 1},
	}
	tester := ui.NewTester(o.view, 900, 700)
	for _, coord := range []pt{{X: 100, Y: 200}, {X: 300, Y: 200}, {X: 560, Y: 200}, {X: 730, Y: 450}} {
		tester.Move(coord.X, coord.Y)
		if got := tester.Cursor(); got != ui.CursorCrosshair {
			t.Fatalf("pointer disappeared near overlapping windows at %+v: %v", coord, got)
		}
	}
}

func TestMosaicModesViaToolbar(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 60, Y: 60, W: 530, H: 360}
	o.block = 14
	o.shot = gradientShot(900, 700)
	o.bmp = ui.NewBitmap(o.shot.Image)
	o.ready = true
	tester := ui.NewTester(o.view, 900, 700)
	tester.Key(0, ui.KeyM)
	if o.tool != toolMosaic || o.mosaic != mosaicBox {
		t.Fatal("M should select rectangular mosaic by default")
	}
	tester.Press(110, 120)
	tester.Move(220, 210)
	preview := tester.Image()
	if got := preview.RGBAAt(140, 120); got == o.shot.Image.RGBAAt(140, 120) {
		t.Error("the in-progress rectangular mosaic has no outline")
	}
	tester.Release(220, 210)
	if list := o.annots.list; len(list) != 1 || list[0].mosaic().bitmap == nil || len(list[0].mosaic().points) != 0 {
		t.Fatalf("the box did not produce a rectangular mosaic: %+v", list)
	}

	chooseShape := func(shape mosaicShape) {
		t.Helper()
		for _, item := range o.tb.items {
			if item.action == actMosaicShape && item.shape == shape {
				at := item.b.center()
				tester.Move(at.X, at.Y)
				tester.Press(at.X, at.Y)
				tester.Release(at.X, at.Y)
				return
			}
		}
		t.Fatalf("mosaic mode %v not in toolbar", shape)
	}
	chooseShape(mosaicBrush)
	if o.mosaic != mosaicBrush {
		t.Fatal("brush button did not select the brush")
	}
	tester.Press(302, 121)
	tester.Move(422, 121)
	tester.Move(422, 235)
	brushPixel := image.Pt(360, 121)
	unpainted := image.Pt(360, 200)
	if got := tester.Image().RGBAAt(brushPixel.X, brushPixel.Y); got == o.shot.Image.RGBAAt(brushPixel.X, brushPixel.Y) {
		t.Error("the brush did not preview between pointer events")
	}
	tester.Release(422, 235)
	if len(o.annots.list) != 2 || len(o.annots.list[1].mosaic().points) != 3 {
		t.Fatalf("one gesture should add one brush annotation: %+v", o.annots.list)
	}
	if mark := o.annots.list[1]; !mark.hit(pt{X: 360, Y: 121}) || mark.hit(pt{X: 360, Y: 200}) {
		t.Error("the brush should be hit only along the stroke")
	}
	output := o.sess.renderJob().render()
	for _, sample := range []struct {
		at      image.Point
		changed bool
	}{
		{image.Pt(165, 175), true},
		{brushPixel, true},
		{unpainted, false},
	} {
		got := output.RGBAAt(sample.at.X-int(o.sel.X), sample.at.Y-int(o.sel.Y))
		if differs := got != o.shot.Image.RGBAAt(sample.at.X, sample.at.Y); differs != sample.changed {
			t.Errorf("export pixel at %v changed = %v, want %v", sample.at, differs, sample.changed)
		}
	}
	chooseShape(mosaicBox)
	tester.Command("undo")
	if len(o.annots.list) != 1 {
		t.Fatal("undo should remove the entire brush stroke but keep the box")
	}
	tester.Command("redo")
	if len(o.annots.list) != 2 || len(o.annots.list[1].mosaic().points) != 3 || o.mosaic != mosaicBox {
		t.Fatal("redo should restore the brush stroke without changing the selected mode")
	}
}

func TestControlPickFollowsHover(t *testing.T) {
	// Before the accessibility API answers, the window is the target, and a
	// late answer must not shrink the selection behind the pointer's back.
	o := testOverlay(900, 700)
	o.hasSel = false
	o.hasHover = true
	o.hover = box{X: 100, Y: 100, W: 400, H: 250}
	query := &controlQuery{point: image.Pt(140, 135), frame: o.hover}
	o.control, o.sess.axHover = query, query
	o.sess.pickHovered(o)
	if o.sel != o.hover {
		t.Fatalf("waiting for AX selected %+v, want the window", o.sel)
	}
	o.sess.finishControl(o, nil, query, []ax.Element{{Bounds: image.Rect(120, 125, 180, 155)}})
	if o.sel != o.hover || o.sess.axHover != nil {
		t.Fatalf("the late AX answer changed the selection to %+v", o.sel)
	}

	// Once it answers, the control is the target the hover shows.
	o.control, o.sess.axHover = query, query
	o.sess.finishControl(o, nil, query, []ax.Element{{Bounds: image.Rect(120, 125, 180, 155)}})
	if !query.ready {
		t.Fatal("AX answered but the query is not ready")
	}
	o.sess.pickHovered(o)
	if want := (box{X: 120, Y: 125, W: 60, H: 30}); o.sel != want || o.sess.controlPick != query {
		t.Fatalf("hover pick = %+v (%+v), want %+v", o.sel, o.sess.controlPick, want)
	}
}

func TestReleaseKeepsPressTimePick(t *testing.T) {
	o := testOverlay(900, 700)
	o.hasSel = false
	o.ptrKnown = true
	o.ptr = pt{X: 140, Y: 135}
	o.sess.wins = []screen.Window{{ID: 1, PID: -1, Bounds: image.Rect(100, 100, 500, 350), Alpha: 1}}
	o.hover = box{X: 100, Y: 100, W: 400, H: 250}
	o.hasHover = true
	q := &controlQuery{point: image.Pt(140, 135), window: 1, pid: -1, frame: o.hover}
	o.control = q
	o.sess.finishControl(o, nil, q, []ax.Element{{Bounds: image.Rect(120, 125, 180, 155)}})
	want := box{X: 120, Y: 125, W: 60, H: 30}
	o.sess.press(o, ui.InputEvent{})
	if o.mode != modeDragSel || o.sess.drag.pick.bounds != want || o.sess.drag.pick.control != q {
		t.Fatalf("press kept %+v (mode %d), want %+v", o.sess.drag.pick, o.mode, want)
	}
	// A pointer move during the press drops the live control; the release of
	// a click still selects what the hover showed when the press began.
	o.trackWindow()
	o.ptr = pt{X: 141, Y: 136}
	o.sess.release(o)
	if o.sel != want || o.sess.controlPick != q || o.mode != modeIdle || !o.hasSel {
		t.Fatalf("release selected %+v (%+v, mode %d), want %+v", o.sel, o.sess.controlPick, o.mode, want)
	}
}

func TestControlHoverStaysInsideTarget(t *testing.T) {
	o := testOverlay(900, 700)
	q := &controlQuery{window: 7, point: image.Pt(140, 135), ready: true, bounds: box{X: 120, Y: 125, W: 60, H: 30}}
	o.control = q
	o.trackControl(image.Pt(143, 138), screen.Window{ID: 7})
	if o.control != q {
		t.Fatal("a small move inside the found control dropped it")
	}
	o.trackControl(image.Pt(190, 300), screen.Window{ID: 7})
	if o.control != nil {
		t.Fatal("a move off the found control kept it")
	}
}

func TestSessionCompletesDragAcrossOverlays(t *testing.T) {
	left := testOverlay(400, 300)
	right := &overlay{editor: left.editor, sess: left.sess, size: image.Pt(400, 300), shot: &screen.Shot{
		Display: screen.Display{Bounds: image.Rect(400, 0, 800, 300), Scale: 2},
	}}
	s := left.sess
	s.hasSel = false
	s.overlays = append(s.overlays, right)
	left.input(ui.InputEvent{Kind: ui.InputPointerDown, X: 350, Y: 60})
	right.input(ui.InputEvent{Kind: ui.InputPointerMove, X: 110, Y: 140})
	right.input(ui.InputEvent{Kind: ui.InputPointerUp, X: 110, Y: 140})
	want := box{X: 350, Y: 60, W: 160, H: 80}
	if !s.hasSel || s.mode != modeIdle || s.sel != want || s.active != right {
		t.Fatalf("cross-display drag left selection %+v, mode %d, active right %v", s.sel, s.mode, s.active == right)
	}
}
