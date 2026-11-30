package app

import (
	"bytes"
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func requireTextToolbar(t *testing.T, tester *ui.Tester) {
	t.Helper()
	if _, ok := tester.Find("截图工具栏"); !ok {
		t.Fatal("toolbar disappeared while working on a text box")
	}
	if _, ok := tester.AccessByRole(ui.RoleComboBox, "文字字体"); !ok {
		t.Fatal("toolbar is missing the font chooser")
	}
}

func textTestFont() string {
	fonts := textFontChoices()
	if slices.Contains(fonts, "Menlo") {
		return "Menlo"
	}
	if len(fonts) > 1 {
		return fonts[1]
	}
	return ""
}

func chooseTextTestFont(t *testing.T, tester *ui.Tester, family string) {
	t.Helper()
	if err := tester.Click("文字字体"); err != nil {
		t.Fatal(err)
	}
	tester.Type(family)
	tester.Key(0, ui.KeyEnter)
}

func setTextTestSize(t *testing.T, tester *ui.Tester, o *overlay, size string) {
	t.Helper()
	for _, item := range o.tb.items {
		if item.action != actFont {
			continue
		}
		readout := numericItemRects(item.b).readout.center()
		tester.ClickAt(readout.X, readout.Y)
		if _, ok := tester.AccessByRole(ui.RoleTextField, "字号数值"); !ok {
			t.Fatal("clicking the font size did not open the inline number field")
		}
		tester.Type(size)
		tester.Key(0, ui.KeyEnter)
		return
	}
	t.Fatal("toolbar is missing the font size")
}

func TestTextBoxFontAndUndo(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 50, Y: 50, W: 600, H: 500}
	o.styles[toolText].FontSize = 73
	tester := ui.NewTester(o.view, 900, 700)
	tester.Key(0, ui.KeyT)
	family := textTestFont()
	if family != "" {
		chooseTextTestFont(t, tester, family)
		if o.textFamily != family || len(o.annots.list) != 0 {
			t.Fatalf("toolbar font choice was not applied to the text tool: %q", o.textFamily)
		}
	}
	bounds := box{X: 110, Y: 125, W: 55, H: 205}
	tester.Press(165, 330)
	requireTextToolbar(t, tester)
	tester.Move(110, 125)
	requireTextToolbar(t, tester)
	tester.Release(110, 125)
	if o.text == nil || o.mode != modeText || o.text.mark.localBounds() != bounds {
		t.Fatalf("reverse drag did not open a vertical text box: %+v", o.text)
	}
	field, ok := tester.AccessByRole(ui.RoleTextField, "标注文字")
	if !ok || field.Bounds != bounds.rect() {
		t.Fatalf("expected inline text input at %+v, got %+v", bounds, field.Bounds)
	}
	requireTextToolbar(t, tester)
	initial := o.text.mark.text().size
	if initial != initialTextSize(bounds) || initial == 73 {
		t.Fatalf("initial size = %v, wanted a size derived from the box", initial)
	}
	tester.Type("竖排\nExample")
	focused := tester.Focused("标注文字")
	valueBeforeConfirm := o.text.value
	tester.Key(ui.Cmd, ui.KeyEnter)
	if o.text != nil || len(o.annots.list) != 1 || o.annots.selected() != 0 {
		t.Fatalf("confirm left active=%v, marks=%d, selection=%d after focus=%v, text=%q",
			o.text != nil, len(o.annots.list), o.annots.selected(), focused, valueBeforeConfirm)
	}
	if text := o.annots.list[0].text(); text.family != family || text.size != initial || text.value != "竖排\nExample" {
		t.Fatalf("committed text changed font, initial size or contents: %+v", text)
	}

	setTextTestSize(t, tester, o, "52")
	if text := o.annots.list[0].text(); text.size != 52 || text.layout == nil {
		t.Fatalf("editing the toolbar size did not reflow the text: %+v", text)
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	if o.annots.list[0].text().size != initial {
		t.Fatal("undo did not restore the initial size")
	}
	tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
	if o.annots.list[0].text().size != 52 {
		t.Fatal("redo did not restore the manually chosen size")
	}

	before := o.annots.list[0]
	tester.Press(165, 330)
	tester.Move(320, 200)
	tester.Release(320, 200)
	resized := o.annots.list[0]
	if geometryBounds(resized) != (box{X: 110, Y: 125, W: 210, H: 75}) || resized.text().size != before.text().size {
		t.Fatalf("resizing the annotation changed its font size: %+v", resized)
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	if got := o.annots.list[0]; geometryBounds(got) != geometryBounds(before) || got.text().layout != before.text().layout {
		t.Fatal("undo did not restore the original text geometry and layout")
	}
	if family != "" {
		chooseTextTestFont(t, tester, systemTextFont)
		if text := o.annots.list[0].text(); text.family != "" || text.size != 52 {
			t.Fatalf("selected text did not change font at the chosen size: %+v", text)
		}
		tester.Key(ui.Cmd, ui.KeyZ)
		if o.annots.list[0].text().family != family {
			t.Fatal("undo did not restore the previous font")
		}
	}
	tester.Press(345, 180)
	tester.Move(495, 225)
	tester.Release(495, 225)
	if draft := o.sess.editingText(); draft == nil || geometryBounds(draft.mark) != (box{X: 345, Y: 180, W: 150, H: 45}) || len(o.annots.list) != 1 {
		t.Fatal("dragging blank canvas did not open a second text box")
	}
	tester.Type("Next")
	tester.Key(ui.Cmd, ui.KeyEnter)
	if len(o.annots.list) != 2 || o.annots.selected() != 1 || o.annots.list[1].text().value != "Next" {
		t.Fatal("the second text box did not commit as a separate selection")
	}
}

func TestTextDraftKeepsCaretAndGeometry(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 50, Y: 50, W: 600, H: 500}
	tester := ui.NewTester(o.view, 900, 700)
	tester.Key(0, ui.KeyT)
	tester.Press(110, 125)
	tester.Move(320, 193)
	tester.Release(320, 193)
	draft := o.sess.editingText()
	if draft == nil {
		t.Fatal("drag did not open a text draft")
	}
	before := geometryBounds(draft.mark)
	tester.Type("A界B")
	tester.Key(0, ui.KeyLeft)
	family := textTestFont()
	if family != "" {
		chooseTextTestFont(t, tester, family)
		if o.sess.editingText() != draft || draft.mark.text().family != family || !tester.Focused("标注文字") {
			t.Fatal("font change did not update the same focused draft")
		}
	}
	tester.Type("x")
	if draft.value != "A界xB" {
		t.Fatalf("font change moved the caret: %q", draft.value)
	}
	setTextTestSize(t, tester, o, "37")
	if o.sess.editingText() != draft || draft.mark.text().size != 37 || !tester.Focused("标注文字") {
		t.Fatal("size change did not update the same focused draft")
	}
	tester.Type("y")
	if draft.value != "A界xyB" {
		t.Fatalf("size change moved the caret: %q", draft.value)
	}

	tester.Press(before.maxX(), before.maxY())
	tester.Move(182, 320)
	requireTextToolbar(t, tester)
	next := box{X: 110, Y: 125, W: 72, H: 195}
	field, visible := tester.AccessByRole(ui.RoleTextField, "标注文字")
	if o.sess.editingText() != draft || !visible || field.Bounds.W != next.W {
		t.Fatalf("dragging the draft corner did not resize its editor live: %+v", field.Bounds)
	}
	tester.CancelPress()
	if o.sess.editingText() != draft || geometryBounds(draft.mark) != before {
		t.Fatal("canceling the pointer press did not restore the draft box")
	}
	tester.Press(before.maxX(), before.maxY())
	tester.Move(182, 320)
	tester.Release(182, 320)
	tester.Type("z")
	if o.sess.editingText() != draft || geometryBounds(draft.mark) != next || draft.value != "A界xyzB" || draft.mark.text().size != 37 {
		t.Fatal("resizing did not preserve the same draft, caret and chosen size")
	}
	if len(o.annots.list) != 0 || o.annots.canUndo() {
		t.Fatal("draft changes were committed before confirmation")
	}
	tester.Key(0, ui.KeyEscape)
	if o.sess.editingText() != nil || len(o.annots.list) != 0 || o.annots.canUndo() {
		t.Fatal("Escape did not discard the entire unconfirmed draft")
	}
}

func TestReopenedTextDraftCommitsOnce(t *testing.T) {
	for _, change := range []string{"geometry", "style", "geometry and style"} {
		t.Run(change, func(t *testing.T) {
			o := testOverlay(900, 700)
			o.sel = box{X: 50, Y: 50, W: 600, H: 500}
			mark := annot{tool: toolText, from: pt{X: 110, Y: 125}, to: pt{X: 320, Y: 195}, color: palette[0],
				data: (textMark{value: "Reopened text", size: 20, boxed: true}).laidOut(box{X: 110, Y: 125, W: 210, H: 70})}
			o.annots.list = []annot{mark}
			tester := ui.NewTester(o.view, 900, 700)
			tester.ClickAt(180, 152)
			tester.ClickAt(180, 152)
			draft := o.sess.editingText()
			if draft == nil {
				t.Fatal("double-click did not reopen the text")
			}
			wantBox, wantSize := geometryBounds(mark), mark.text().size
			if change != "style" {
				tester.Press(320, 195)
				tester.Move(355, 232)
				tester.Release(355, 232)
				wantBox = box{X: 110, Y: 125, W: 245, H: 107}
			}
			if change != "geometry" {
				setTextTestSize(t, tester, o, "34")
				wantSize = 34
			}
			if o.annots.list[0] != mark || o.annots.canUndo() {
				t.Fatal("draft edits modified the committed mark or undo history")
			}
			focused := tester.Focused("标注文字")
			tester.Key(ui.Cmd, ui.KeyEnter)
			if o.sess.editingText() != nil || len(o.annots.past) != 1 || o.annots.selected() != 0 {
				t.Fatalf("confirm left active=%v, undo steps=%d, selection=%d after focus=%v",
					o.sess.editingText() != nil, len(o.annots.past), o.annots.selected(), focused)
			}
			updated := o.annots.list[0]
			if geometryBounds(updated) != wantBox || updated.text().size != wantSize || updated.text().value != mark.text().value {
				t.Fatalf("confirmed edit stored the wrong geometry, size or text: %+v", updated)
			}
			tester.Key(ui.Cmd, ui.KeyZ)
			if o.annots.list[0] != mark || o.annots.canUndo() {
				t.Fatal("one undo did not restore the mark before editing")
			}
			tester.Key(ui.Cmd|ui.Shift, ui.KeyZ)
			if o.annots.list[0] != updated {
				t.Fatal("redo did not restore the confirmed text edit")
			}
		})
	}
}

func TestToolbarToolChangeConfirmsTextDraft(t *testing.T) {
	o := testOverlay(900, 700)
	o.sel = box{X: 50, Y: 50, W: 600, H: 500}
	tester := ui.NewTester(o.view, 900, 700)
	tester.Key(0, ui.KeyT)
	tester.Press(110, 125)
	tester.Move(320, 195)
	tester.Release(320, 195)
	tester.Type("Confirm from the toolbar")
	for _, item := range o.tb.items {
		if item.action == actTool && item.tool == toolRect {
			point := item.b.center()
			tester.ClickAt(point.X, point.Y)
			if o.sess.editingText() != nil || len(o.annots.list) != 1 || len(o.annots.past) != 1 ||
				o.annots.list[0].text().value != "Confirm from the toolbar" || o.tool != toolRect {
				t.Fatal("toolbar tool change did not commit the draft before switching tools")
			}
			return
		}
	}
	t.Fatal("toolbar is missing the rectangle tool")
}

func TestLegacyTextProjectStillRenders(t *testing.T) {
	canvas := image.Rect(0, 0, 220, 150)
	point := pt{X: 16, Y: 16}
	project := &captureProject{base: image.NewRGBA(canvas), scale: 1, size: box{W: 220, H: 150}, marks: []annot{
		{tool: toolText, from: point, to: point, color: palette[0], data: textMark{value: "Point text", size: 18}},
		{tool: toolText, from: pt{X: 16, Y: 85}, to: pt{X: 175, Y: 120}, color: palette[0], data: textMark{value: "Old box", boxed: true}},
	}}
	raw, err := project.encode()
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := decodeProject(raw)
	if err != nil {
		t.Fatal(err)
	}
	if pointText, oldBox := loaded.marks[0].text(), loaded.marks[1].text(); pointText.boxed || pointText.size != 18 || !oldBox.boxed || oldBox.size <= 0 {
		t.Fatalf("legacy text was not restored: point %+v, box %+v", pointText, oldBox)
	}
	pixels := loaded.render()
	for _, area := range []image.Rectangle{image.Rect(16, 16, 175, 65), image.Rect(16, 85, 175, 120)} {
		painted := false
		for y := area.Min.Y; y < area.Max.Y && !painted; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				if pixels.RGBAAt(x, y).A > 0 {
					painted = true
					break
				}
			}
		}
		if !painted {
			t.Errorf("legacy text did not render in %v", area)
		}
	}
}

func TestTextBoxLayoutAndProjectRoundTrip(t *testing.T) {
	value := "漢字 e\u0301👨‍👩‍👧‍👦\n文字"
	columns := verticalTextColumns(value)
	if !slices.Equal(columns, []string{"漢\n字\n \ne\u0301\n👨‍👩‍👧‍👦", "文\n字"}) {
		t.Fatalf("vertical typesetting split a grapheme: %q", columns)
	}
	wide := box{X: 20, Y: 20, W: 210, H: 65}
	tall := box{X: 20, Y: 20, W: 65, H: 210}
	family := "monospace"
	for _, bounds := range []box{wide, tall} {
		mark := annot{tool: toolText, color: ui.RGB(215, 35, 25), from: pt{X: bounds.X, Y: bounds.Y}, to: pt{X: bounds.maxX(), Y: bounds.maxY()},
			data: (textMark{value: value, family: family, size: 16, boxed: true}).laidOut(bounds)}
		layout := mark.text().layout
		if layout == nil {
			t.Fatalf("no layout for %+v", bounds)
		}
		if bounds == tall && (len(layout.lines) != 2 || layout.lines[0].x <= layout.lines[1].x) {
			t.Fatal("vertical columns did not run right to left")
		}
		for _, line := range layout.lines {
			w, h := line.shaped.Size()
			area := bounds.inset(textBoxInset)
			if line.x < 0 || line.x+w > area.W || h > area.H {
				t.Fatalf("shaped text spills out of %+v", bounds)
			}
		}
		canvas := image.Rect(0, 0, 260, 260)
		project := &captureProject{base: image.NewRGBA(canvas), scale: 1, size: box{W: 260, H: 260}, marks: []annot{mark}}
		pixels := project.render()
		inked := 0
		inkBounds := bounds.pixels(1, image.Point{})
		for y := range canvas.Dy() {
			for x := range canvas.Dx() {
				if pixels.RGBAAt(x, y).A == 0 {
					continue
				}
				inked++
				if !image.Pt(x, y).In(inkBounds) {
					t.Fatalf("export painted outside the selected text box at (%d, %d)", x, y)
				}
			}
		}
		if inked == 0 {
			t.Fatal("the fitted text was missing in the export")
		}
		encoded, err := project.encode()
		if err != nil {
			t.Fatal(err)
		}
		reopened, err := decodeProject(encoded)
		if err != nil {
			t.Fatal(err)
		}
		if got := reopened.marks[0]; geometryBounds(got) != bounds || got.text().size != 16 || got.text().family != family || !bytes.Equal(reopened.render().Pix, pixels.Pix) {
			t.Fatal("reopening the project changed the text box, font or rendered pixels")
		}
	}
	wideText := textMark{value: "A long line that wraps in the drawn box at its chosen size", family: family, size: 30}
	wrapped := layoutBoxText(wideText, box{W: 260, H: 36})
	if wrapped == nil || len(wrapped.lines[0].shaped.Lines()) <= 1 || wrapped.height <= 36 {
		t.Fatal("long horizontal text did not wrap at the box width")
	}
}
