package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"
	"snipaste/internal/screen"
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
		o.press(ui.InputEvent{})
		if o.mode != modeDraw || o.cur == nil {
			t.Fatalf("press started mode %v with %v", o.mode, o.cur)
		}
		o.ptr = pt{X: 200, Y: 180}
		o.dragging()
		o.release(ui.InputEvent{})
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
		o.press(ui.InputEvent{})
		for _, p := range []pt{{X: 80, Y: 90}, {X: 100, Y: 110}} {
			o.ptr = p
			o.dragging()
		}
		o.release(ui.InputEvent{})
		if len(o.annots.list) != 1 {
			t.Fatalf("%d annotations after a stroke, want 1", len(o.annots.list))
		}
		if got := len(o.annots.list[0].pts); got < 3 {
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
		o.press(ui.InputEvent{})
		o.ptr = pt{X: 120, Y: 110}
		o.dragging()
		o.release(ui.InputEvent{})
		if len(o.annots.list) != 1 {
			t.Fatalf("%d annotations after a mosaic, want 1", len(o.annots.list))
		}
		if o.annots.list[0].mosaic == nil {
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

	o.key(ui.InputEvent{Key: ui.KeyR})
	if o.tool != toolRect {
		t.Errorf("R picked %v, want the rectangle", o.tool)
	}
	o.key(ui.InputEvent{Key: ui.KeyM})
	if o.tool != toolMosaic {
		t.Errorf("M picked %v, want the mosaic", o.tool)
	}

	o.annots.add(annot{tool: toolRect})
	o.key(ui.InputEvent{Key: ui.KeyZ, Mods: ui.Cmd})
	if len(o.annots.list) != 0 {
		t.Errorf("Command-Z left %d annotations", len(o.annots.list))
	}
	o.key(ui.InputEvent{Key: ui.KeyZ, Mods: ui.Cmd | ui.Shift})
	if len(o.annots.list) != 1 {
		t.Errorf("Shift-Command-Z brought back %d annotations, want 1", len(o.annots.list))
	}

	// Delete undoes, as it does in a capture: nothing is selected for it to
	// remove.
	o.key(ui.InputEvent{Key: ui.KeyDelete})
	if len(o.annots.list) != 0 {
		t.Errorf("Delete left %d annotations, want the undo it stands for", len(o.annots.list))
	}

	o.key(ui.InputEvent{Key: ui.KeyA, Mods: ui.Cmd})
	if got, want := o.sel, o.viewArea(); got != want || !o.hasSel {
		t.Errorf("Command-A selected %+v (there %v), want %+v", got, o.hasSel, want)
	}

	o.tool = toolArrow
	o.key(ui.InputEvent{Key: ui.KeyEscape})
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

	o.act(tbItem{action: actClose, enabled: true})
	if o.tool != toolSelect || o.mode != modeIdle {
		t.Errorf("close left tool %v and mode %v", o.tool, o.mode)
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
	tester.Release(300, 250)
	if !o.hasSel {
		t.Fatal("a drag left no selection")
	}
	if got, want := o.sel, (box{X: 100, Y: 100, W: 200, H: 150}); got != want {
		t.Errorf("the drag selected %+v, want %+v", got, want)
	}

	tester.Key(0, ui.KeyEscape)
	if o.hasSel || !o.sel.empty() {
		t.Errorf("Escape left selection %+v (there %v)", o.sel, o.hasSel)
	}
}
