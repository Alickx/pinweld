package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestStickerCopyPasteSteps checks that a drawn sticker is what a copy takes,
// and that each paste steps away from the one before it.
func TestStickerCopyPasteSteps(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 400, H: 300}
	tester := ui.NewTester(overlay.view, 900, 700)

	tester.Key(0, ui.KeyB)
	tester.Press(200, 200)
	tester.Release(240, 240)
	if len(overlay.annots.list) != 1 {
		t.Fatalf("sticker was not drawn: %+v", overlay.annots.list)
	}
	if overlay.annots.selected() != 0 {
		t.Fatal("a drawn sticker left nothing selected to copy")
	}

	tester.Key(ui.Cmd, ui.KeyC)
	if overlay.sess.app.copiedAnnot == nil || overlay.sess.app.copiedAnnot.tool != toolSticker {
		t.Fatalf("copy took %+v", overlay.sess.app.copiedAnnot)
	}
	// Copying a mark keeps the capture open: the whole picture is not away.
	if len(overlay.sess.overlays) == 0 {
		t.Fatal("copying a mark closed the capture")
	}

	tester.Key(ui.Cmd, ui.KeyV)
	tester.Key(ui.Cmd, ui.KeyV)
	if len(overlay.annots.list) != 3 {
		t.Fatalf("pastes added %d annotations, want 3", len(overlay.annots.list))
	}
	first := overlay.annots.list[0].from
	for step, mark := range overlay.annots.list[1:] {
		want := pt{X: first.X + float32(pasteStep*(step+1)), Y: first.Y + float32(pasteStep*(step+1))}
		if mark.from != want {
			t.Errorf("paste %d landed at %+v, want %+v", step+1, mark.from, want)
		}
		if mark.sticker() != overlay.annots.list[0].sticker() {
			t.Errorf("paste %d took sticker %v", step+1, mark.sticker())
		}
	}
}

// TestPastedBadgeTakesNextNumber checks that a copied badge counts again where
// it lands instead of repeating the number it was copied with.
func TestPastedBadgeTakesNextNumber(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 400, H: 300}
	tester := ui.NewTester(overlay.view, 900, 700)

	tester.Key(0, ui.KeyN)
	tester.Press(150, 150)
	tester.Release(150, 150)
	tester.Press(300, 150)
	tester.Release(300, 150)
	if len(overlay.annots.list) != 2 || overlay.annots.list[1].number() != 2 {
		t.Fatalf("badges = %+v", overlay.annots.list)
	}
	tester.Key(ui.Cmd, ui.KeyC)
	tester.Key(ui.Cmd, ui.KeyV)
	if len(overlay.annots.list) != 3 {
		t.Fatalf("paste added %d annotations, want 3", len(overlay.annots.list))
	}
	if got := overlay.annots.list[2].number(); got != 3 {
		t.Fatalf("pasted badge number = %d, want 3", got)
	}
}

// TestPastedTextKeepsItsBox checks that a boxed text keeps its size and layout
// when it is copied and pasted.
func TestPastedTextKeepsItsBox(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 400, H: 300}
	bounds := box{X: 140, Y: 140, W: 160, H: 60}
	overlay.annots.add(annot{tool: toolText, color: ui.RGB(0, 0, 0), width: 2, from: pt{X: bounds.X, Y: bounds.Y}, to: pt{X: bounds.maxX(), Y: bounds.maxY()},
		data: textMark{value: "复制粘贴", size: 18, boxed: true}.laidOut(bounds)})
	overlay.annots.selectAt(0)

	if !overlay.sess.copyMark() {
		t.Fatal("a text annotation was not copied")
	}
	if !overlay.sess.pasteMark() {
		t.Fatal("a copied text annotation was not pasted")
	}
	pasted := overlay.annots.list[1]
	if got := pasted.text(); got.value != "复制粘贴" || !got.boxed || got.layout == nil {
		t.Fatalf("pasted text = %+v", got)
	}
	if pasted.bounds().W != overlay.annots.list[0].bounds().W {
		t.Fatalf("pasted text box = %+v, want the size of the one it copied", pasted.bounds())
	}
}

// TestBakedPixelsAreRefusedCopy checks that an annotation showing a picture of
// where it sat is not copied, since the picture would land somewhere else.
func TestBakedPixelsAreRefusedCopy(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 400, H: 300}
	for _, kind := range []tool{toolLens, toolRepair} {
		overlay.annots.list = nil
		overlay.annots.selectAt(-1)
		overlay.annots.add(annot{tool: kind, from: pt{X: 150, Y: 150}, to: pt{X: 250, Y: 250}})
		overlay.annots.selectAt(0)
		if overlay.sess.copyMark() {
			t.Errorf("%v was copied, but its pixels do not follow it", kind.label())
		}
		if overlay.sess.app.copiedAnnot != nil {
			t.Errorf("%v reached the clipboard", kind.label())
		}
		if overlay.sess.hint == "" {
			t.Errorf("%v was refused without a hint", kind.label())
		}
	}
}

// TestPasteEmptyClipboardDoesNothing checks that pasting without a copied mark
// leaves the capture untouched.
func TestPasteEmptyClipboardDoesNothing(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 400, H: 300}
	overlay.annots.add(annot{tool: toolRect, from: pt{X: 150, Y: 150}, to: pt{X: 250, Y: 250}})
	overlay.annots.selectAt(0)
	if overlay.sess.pasteMark() {
		t.Fatal("paste reported work with an empty clipboard")
	}
	if len(overlay.annots.list) != 1 {
		t.Fatalf("paste with an empty clipboard added %d annotations", len(overlay.annots.list)-1)
	}
}

// TestRedactedCaptureCopiesMarks checks that a mask on the picture does not
// take copying and pasting away from the marks around it.
func TestRedactedCaptureCopiesMarks(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 400, H: 300}
	overlay.annots.add(annot{tool: toolRedact, from: pt{X: 120, Y: 120}, to: pt{X: 200, Y: 160}})
	overlay.annots.add(annot{tool: toolRect, from: pt{X: 230, Y: 130}, to: pt{X: 330, Y: 200}})
	overlay.annots.selectAt(1)
	if !overlay.sess.copyMark() {
		t.Fatal("a mark beside a mask was not copied")
	}
	if !overlay.sess.pasteMark() {
		t.Fatal("a copied mark was not pasted beside a mask")
	}
	if len(overlay.annots.list) != 3 {
		t.Fatalf("paste beside a mask left %d annotations, want 3", len(overlay.annots.list))
	}
}

// TestMenuCopyPasteMarksCoverShortcuts checks the edit commands of the menus,
// which is how macOS hands Cmd+C and Cmd+V to the capture: the Edit menu of
// the system takes them before the window sees the keys.
func TestMenuCopyPasteMarksCoverShortcuts(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 400, H: 300}
	tester := ui.NewTester(overlay.view, 900, 700)

	tester.Key(0, ui.KeyR)
	tester.Press(150, 150)
	tester.Release(250, 220)
	if len(overlay.annots.list) != 1 {
		t.Fatalf("rectangle was not drawn: %+v", overlay.annots.list)
	}
	tester.Command("copy")
	if overlay.sess.app.copiedAnnot == nil {
		t.Fatal("the copy command of the Edit menu copied no annotation")
	}
	if len(overlay.sess.overlays) == 0 {
		t.Fatal("the copy command of the Edit menu closed the capture")
	}
	tester.Command("paste")
	if len(overlay.annots.list) != 2 {
		t.Fatalf("the paste command of the Edit menu left %d annotations, want 2", len(overlay.annots.list))
	}
	if got := overlay.annots.list[1]; got.from != (pt{X: 162, Y: 162}) {
		t.Fatalf("the pasted rectangle landed at %+v, want the step after the one it copied", got.from)
	}
}

// TestPasteCommandLeavesTextDraftAlone checks that the clipboard of a text box
// being typed in stays the text field's, and pastes no annotation there.
func TestPasteCommandLeavesTextDraftAlone(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.sess.app.copiedAnnot = &annot{tool: toolRect, from: pt{X: 0, Y: 0}, to: pt{X: 40, Y: 40}}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 400, H: 300}
	tester := ui.NewTester(overlay.view, 900, 700)

	tester.Key(0, ui.KeyT)
	tester.Press(160, 160)
	tester.Release(240, 210)
	if overlay.text == nil {
		t.Fatal("the text box did not open for typing")
	}
	tester.Command("paste")
	if overlay.text == nil {
		t.Fatal("the paste command closed the text box being typed in")
	}
	if len(overlay.annots.list) != 0 {
		t.Fatalf("the paste command of a text box added %d annotations", len(overlay.annots.list))
	}
}

// TestSelectAllCommandSelectsTheDisplay checks the edit command macOS sends for
// Cmd+A, which the Edit menu takes before the capture sees the key, and that a
// privacy mask keeps the selection it fixed.
func TestSelectAllCommandSelectsTheDisplay(t *testing.T) {
	overlay := testOverlay(900, 700)
	overlay.sess.app = &app{}
	overlay.ready = true
	overlay.sel = box{X: 100, Y: 100, W: 80, H: 60}
	overlay.hasSel = true
	tester := ui.NewTester(overlay.view, 900, 700)

	tester.Command("selectAll")
	if overlay.sel != overlay.viewArea() || !overlay.hasSel {
		t.Fatalf("the select all command chose %+v, want the display %+v", overlay.sel, overlay.viewArea())
	}

	masked := box{X: 120, Y: 120, W: 60, H: 40}
	overlay.sel, overlay.hasSel = masked, true
	overlay.annots.add(annot{tool: toolRedact, from: pt{X: masked.X, Y: masked.Y}, to: pt{X: masked.maxX(), Y: masked.maxY()}})
	tester.Command("selectAll")
	if overlay.sel != masked || len(overlay.annots.list) != 1 {
		t.Fatalf("select all moved a masked capture: %+v, %d annotations", overlay.sel, len(overlay.annots.list))
	}
}
