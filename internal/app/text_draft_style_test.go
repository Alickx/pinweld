package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTextDraftStylesStayWithDraft(t *testing.T) {
	o := testOverlay(900, 700)
	s := o.sess
	s.tool = toolText
	s.fontSize, s.textFamily = 48, "monospace"
	color := ui.RGB(200, 50, 15)
	s.color, s.colors[toolText] = color, color
	mark := annot{tool: toolText, color: color, from: pt{X: 25, Y: 25}, to: pt{X: 210, Y: 85},
		data: textMark{value: "Example", size: 20, boxed: true}}
	s.annots.list = []annot{mark}
	s.annots.selectAt(0)
	if _, index := s.currentStyle(); index != 0 {
		t.Fatal("the text tool did not target the selected text annotation")
	}

	s.openTextEditor(o, mark, 0)
	edit := o.text
	s.setTextFont("serif")
	swatch := ui.RGB(30, 110, 230)
	s.applyStyle(tbItem{action: actColor, swatch: swatch})
	s.applyStyle(tbItem{action: actOpacity, size: 55})
	s.applyStyle(tbItem{action: actFont, size: 31})
	style, index := s.currentStyle()
	if index != -1 || style.family != "serif" || style.font != 31 || !sameColor(style.color, swatch) || alphaToPercent(style.color.A) != 55 || !edit.manualSize {
		t.Fatalf("style changes did not target the draft: %+v", style)
	}
	if s.annots.list[0] != mark || s.annots.canUndo() || s.fontSize != 48 || s.textFamily != "monospace" || s.colors[toolText] != color {
		t.Fatal("draft styles changed the committed mark or tool defaults")
	}
}

func TestTextDraftNumericDragRejectsReplacementDraft(t *testing.T) {
	o := testOverlay(900, 700)
	s := o.sess
	s.tool = toolText
	mark := annot{tool: toolText, color: ui.RGB(200, 50, 15), from: pt{X: 25, Y: 25}, to: pt{X: 210, Y: 85},
		data: textMark{value: "Example", size: 20, boxed: true}}
	s.openTextEditor(o, mark, -1)
	edit := o.text
	item := tbItem{action: actFont, numeric: numFont, b: box{X: 100, Y: 300, W: numItemDefaultW, H: tbButton}}
	track := numericItemRects(item.b)
	end := pt{X: track.trackLeft + track.trackSpan, Y: track.trackY}
	s.startNumericDrag(o, item, end, 0)
	if got := s.previewTextMark(edit).text().size; got != numFont.spec().max || edit.mark.text().size != 20 || edit.manualSize {
		t.Fatalf("drag preview changed the draft or showed the wrong size: %v", got)
	}
	s.finishNumericDrag(o, end.X, 0, true)
	if edit.mark.text().size != 20 || edit.manualSize {
		t.Fatal("canceling a size drag changed the draft")
	}

	s.startNumericDrag(o, item, end, 0)
	drag := s.numDrag
	o.text = &textEdit{mark: mark, value: mark.text().value, editing: -1}
	style, index := s.currentStyle()
	if got := s.numericDisplayValue(numFont, style, index); got != 20 || s.targetStillValid(drag.target, drag.baseStyle) {
		t.Fatal("a previous draft's numeric drag remained attached after replacement")
	}
	s.finishNumericDrag(o, end.X, 0, false)
	if o.text.mark.text().size != 20 || o.text.manualSize || s.annots.canUndo() {
		t.Fatal("a stale numeric drag changed the new draft")
	}
}

func TestTextDraftSizeBlurKeepsFontPickerOpen(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 50, Y: 50, W: 600, H: 480}
	tester := ui.NewTester(o.view, 900, 700)
	tester.Key(0, ui.KeyT)
	tester.Press(140, 120)
	tester.Move(360, 180)
	tester.Release(360, 180)
	edit := o.text
	if edit == nil {
		t.Fatal("drag did not open an inline text field")
	}
	var size box
	for _, item := range o.tb.items {
		if item.numeric == numFont {
			size = item.b
			break
		}
	}
	if size.empty() {
		t.Fatal("no size control while editing text")
	}
	readout := numericItemRects(size).readout.center()
	tester.ClickAt(readout.X, readout.Y)
	tester.Type("37")
	if err := tester.Click("文字字体"); err != nil {
		t.Fatal(err)
	}
	if o.sess.numEdit != nil || o.text != edit || edit.mark.text().size != 37 {
		t.Fatal("focusing the font picker did not finish the current draft's size edit")
	}
	if node, ok := tester.AccessByRole(ui.RoleComboBox, "文字字体"); !ok || !node.Expanded {
		t.Fatal("finishing the size edit closed the font picker")
	}
}
