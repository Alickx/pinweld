package app

import (
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

const systemTextFont = "系统默认"

var toolbarFontTheme = func() *ui.Theme {
	theme := ui.DarkTheme()
	theme.Spacing = 3
	return theme
}()

var textFontChoices = sync.OnceValue(func() []string {
	families := ui.FontFamilies()
	choices := make([]string, 1, len(families)+1)
	choices[0] = systemTextFont
	for _, font := range families {
		choices = append(choices, font.Name)
	}
	return choices
})

func (s *session) finishTextBox(o *overlay) {
	mark := *s.cur
	s.cur = nil
	bounds := boxBetween(mark.from, mark.to)
	if bounds.W < textBoxMinSide || bounds.H < textBoxMinSide {
		return
	}
	mark.from = pt{X: bounds.X, Y: bounds.Y}
	mark.to = pt{X: bounds.maxX(), Y: bounds.maxY()}
	size := initialTextSize(bounds)
	if s.manualTextSize {
		size = s.fontSize
	}
	mark.data = textMark{size: size, family: s.textFamily, boxed: true}
	// A captured drag can end outside its original overlay. Put the editor on
	// the display that shows the most of the text box.
	visible := bounds.intersected(o.viewArea())
	for _, other := range s.overlays {
		part := bounds.intersected(other.viewArea())
		if part.W*part.H > visible.W*visible.H {
			o, visible = other, part
		}
	}
	s.openTextEditor(o, mark, -1)
}

func (s *session) openTextEditor(o *overlay, mark annot, index int) {
	s.activate(o)
	o.text = &textEdit{mark: mark, value: mark.text().value, editing: index}
	o.text.focus.Focus()
	s.mode = modeText
}

func (s *session) editingText() *textEdit {
	if s.mode == modeText && s.active != nil && s.active.text != nil && s.active.text.mark.tool == toolText {
		return s.active.text
	}
	return nil
}

func (o *overlay) focusTextOrCanvas() {
	if edit := o.text; edit != nil {
		edit.focus.Focus()
	} else {
		o.focus.Focus()
	}
}

func (o *overlay) queueTextFinish(action *tbItem) {
	edit := o.text
	if edit == nil || edit.finishPending {
		return
	}
	edit.afterAction, edit.finishPending = action, true
	// Move focus while the field is still mounted so it can finish processing input.
	o.focus.Focus()
	o.sess.refresh(nil)
}

func (o *overlay) queueTextToolbarAction(item tbItem) bool {
	if o.sess.active != o || o.sess.editingText() == nil {
		return false
	}
	o.queueTextFinish(&item)
	return true
}

func (o *overlay) finishQueuedText() {
	if edit := o.text; edit != nil && edit.finishReady {
		o.sess.commitText(o)
		if action := edit.afterAction; action != nil {
			o.act(*action)
		}
	}
}

func (e *textEdit) updatedMark() annot {
	text := e.mark.text()
	if text.value != e.value {
		text.value = e.value
		e.mark.data = text.laidOut(boxBetween(e.mark.from, e.mark.to))
	}
	return e.mark
}

func (o *overlay) textEditorBounds(edit *textEdit) box {
	mark := edit.mark
	if resize := o.sess.textResize; resize != nil && resize.draft == edit {
		mark = resize.preview
	}
	viewport := o.area().inset(4)
	if mark.text().boxed {
		bounds := o.toViewBox(geometryBounds(mark))
		if visible := bounds.intersected(viewport); !visible.empty() {
			return visible
		}
		return bounds.clamp(viewport)
	}
	pos := o.toView(mark.from)
	fontSize := o.sess.previewTextMark(edit).text().size
	if fontSize <= 0 {
		fontSize = defaultFontSize
	}
	height := float32(strings.Count(edit.value, "\n")+1)*fontSize*1.4 + 16
	return (box{X: pos.X, Y: pos.Y, W: 260, H: height}).clamp(viewport)
}

func (o *overlay) buildText(c *ui.Context) {
	edit := o.text
	mark := o.sess.previewTextMark(edit)
	text := mark.text()
	fontSize := text.size
	if fontSize <= 0 {
		fontSize = defaultFontSize
	}
	if text.boxed && o.sess.project != nil {
		_, zoom := o.projectViewport()
		fontSize *= zoom
	}
	bounds := o.textEditorBounds(edit)
	ink, background := mark.color, ui.RGBA(0, 0, 0, 0.28)
	if edit.mark.tool == toolWatermark {
		ink, background = c.Theme().Text, c.Theme().Surface
	}
	ui.TextArea(c.Key("text"), &edit.value).Label("标注文字").Bind(&edit.focus).
		Absolute().Left(bounds.X).Top(bounds.Y).Size(bounds.W, bounds.H).MinWidth(0).MinHeight(0).
		Font(text.family).FontSize(fontSize).TextColor(ink).
		Background(background).Radius(4).Padding(textEditorPadding).
		OnTextKey(func(key ui.TextKey) bool {
			if o.text != edit {
				return false
			}
			switch o.sess.app.keys().shortcutAction(scopeText, ui.InputEvent{Key: key.Key, Mods: key.Mods}) {
			case "confirm-text":
				edit.value = key.Text()
				o.sess.commitText(o)
				return true
			case "cancel":
				o.sess.cancel(o)
				o.sess.refresh(nil)
				return true
			}
			return false
		})
	if edit.finishPending {
		edit.finishReady = true
		c.After(0)
	}
}

func (o *overlay) buildTextFont(c *ui.Context) bool {
	for _, item := range o.tb.items {
		if item.action != actFontFamily {
			continue
		}
		style, _ := o.sess.currentStyle()
		family := style.family
		if family == "" {
			family = systemTextFont
		}
		if family != o.shownTextFont {
			o.textFontChoice, o.shownTextFont = family, family
		}
		bounds := item.b.inset(1)
		hovered := false
		ui.Themed(c.Key("text-font-slot"), toolbarFontTheme).Background(ui.Transparent).
			Absolute().Left(bounds.X).Top(bounds.Y).Size(bounds.W, bounds.H).
			IgnoreInput(o.sess.mode != modeIdle && o.sess.mode != modeText).Children(func() {
			combo := ui.Combobox(c.Key("text-font"), &o.textFontChoice, textFontChoices()).Label("文字字体").
				Fill().MinWidth(0).MinHeight(0).FontSize(12).OnChange(func() {
				family := o.textFontChoice
				if family == systemTextFont {
					family = ""
				}
				o.sess.flushPendingNumericScroll()
				o.sess.setTextFont(family)
				o.focusTextOrCanvas()
				o.sess.refresh(o)
			})
			hovered = combo.Hovered() || combo.Focused()
		})
		return hovered
	}
	return false
}

func (o *overlay) paintEditorMarks(p *ui.Painter, ox, oy float32) {
	var edit *textEdit
	if active := o.sess.active; active != nil && active.text != nil && active.text.mark.tool == toolText {
		edit = active.text
	}
	for i, mark := range o.previewAnnots() {
		if edit == nil || edit.editing != i {
			if resize := o.sess.textResize; resize != nil && resize.draft == nil && resize.index == i {
				mark = resize.preview
			}
			mark.paint(p, ox, oy)
		}
	}
	if o.cur != nil && o.cur.tool == toolText {
		paintTextBoxFrame(p, *o.cur, ox, oy)
	} else if mark, draft, _ := o.sess.textBoxForEditing(); mark.tool == toolText {
		if draft != nil {
			mark.rot = 0
		}
		paintTextBoxFrame(p, mark, ox, oy)
	}
}

func paintTextBoxFrame(p *ui.Painter, mark annot, ox, oy float32) {
	b := boxBetween(mark.from, mark.to).shifted(-ox, -oy)
	if b.empty() {
		return
	}
	draw := func() {
		p.Stroke(b.rect(), ui.RGBA(0, 0, 0, 0.7), 0, 2)
		p.StrokeDashed(b.rect(), ui.RGB(107, 182, 255), 0, 1)
	}
	if mark.rot == 0 {
		draw()
	} else {
		center := mark.center()
		p.Transform(ui.Rotation(mark.rot), center.X-ox, center.Y-oy, draw)
	}
}
