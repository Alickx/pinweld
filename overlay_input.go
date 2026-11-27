package main

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// flash shows a line at the bottom of the window for a moment.
func (e *editor) flash(msg string) {
	e.hint = msg
	e.hintAt = time.Now()
}

// input handles the pointer and the keys of the capture.
func (o *overlay) input(ev ui.InputEvent) bool {
	if o.sess.blurBusy {
		return true
	}
	if o.sess.dimensions != nil {
		if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape {
			o.sess.closeDimensions()
		}
		return true
	}
	if o.sess.replay != nil && ev.Kind != ui.InputKeyDown {
		return true
	}
	switch ev.Kind {
	case ui.InputPointerMove:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.precise = false
		o.trackWindow()
		o.sess.dragging(o)
		return true
	case ui.InputPointerDown:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.precise = false
		o.sess.press(o, ev)
		return true
	case ui.InputPointerUp:
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.sess.release(o)
		return true
	case ui.InputKeyDown:
		return o.sess.key(o, ev)
	case ui.InputCommand:
		switch ev.Text {
		case "undo":
			return o.sess.key(o, ui.InputEvent{Key: ui.KeyZ, Mods: ui.Cmd})
		case "redo":
			return o.sess.key(o, ui.InputEvent{Key: ui.KeyZ, Mods: ui.Cmd | ui.Shift})
		}
	case ui.InputScroll, ui.InputZoom:
		return true
	}
	return false
}

// dragging follows the pointer while something is being dragged. Every
// overlay can take the move, which is how a drag that leaves the window it
// began in keeps going on the next: the selection is in screen points.
func (s *session) dragging(o *overlay) {
	if s.updateDrag(o) {
		s.refresh(o)
	}
}

func (s *session) updateDrag(o *overlay) bool {
	sp := o.toScreen(o.ptr)
	snap := s.snap && !o.precise
	switch s.mode {
	case modeDragSel:
		// The corner under the pointer is what a new region snaps: the
		// corner it came from stays where the drag began.
		end := sp
		if snap {
			end, s.guides = snapPoint(sp, s.dragTargets(), snapReach)
		} else {
			s.guides = nil
		}
		switch {
		case s.region.fixed():
			if region, ok := s.region.at(s.drag.start, end, s.area()); ok && s.regionVisible(region) {
				s.sel = region
			}
		case s.region.ratio > 0:
			s.sel = ratioDrag(s.drag.start, end, s.area(), s.region.ratio, o.mods&ui.Alt != 0)
		default:
			s.sel = draggedRegion(s.drag.start, end, o.mods).clamp(s.area())
		}
	case modeMoveSel:
		next := s.drag.sel.shifted(sp.X-s.drag.start.X, sp.Y-s.drag.start.Y)
		next, s.guides = snappedBox(next, s.dragTargets(), snap)
		if next = next.clamp(s.area()); s.regionVisible(next) {
			s.sel = next
		}
	case modeResizeSel:
		// A grip snaps the edges it drags, so the pointer is what snaps.
		p := sp
		if snap {
			p, s.guides = snapPoint(p, s.dragTargets(), snapReach)
		} else {
			s.guides = nil
		}
		next := resizeSelection(s.drag.sel, s.handle, p)
		if o.mods&ui.Shift != 0 {
			next = keepAspect(s.drag.sel, next, s.handle)
		}
		s.sel = next.clamp(s.area())
		if s.region.ratio > 0 {
			if s.handle == handleS || s.handle == handleN {
				next.W = next.H * s.region.ratio
			} else {
				next.H = next.W / s.region.ratio
			}
			if s.handle == handleN || s.handle == handleNW || s.handle == handleNE {
				next.Y = s.drag.sel.maxY() - next.H
			}
			s.sel = fitRatio(next, s.area(), s.region.ratio)
		}
	case modeMoveAnnot:
		if s.moving < 0 || s.moving >= len(s.annots.list) || (!s.drag.changed && sp == s.drag.start) {
			return false
		}
		// From the annotation as the press found it, so that the moves
		// that come in order do not add up.
		s.recordAnnotDrag()
		next := s.drag.annot.moved(sp.X-s.drag.start.X, sp.Y-s.drag.start.Y)
		next, s.guides = snappedAnnot(next, s.annotTargets(s.moving), snap)
		s.annots.list[s.moving] = next
	case modeRotateAnnot:
		if s.moving < 0 || s.moving >= len(s.annots.list) || (!s.drag.changed && sp == s.drag.start) {
			return false
		}
		base := s.drag.annot
		rot := base.rot + angleTo(base.center(), sp) - s.drag.angle
		if o.mods&ui.Shift != 0 {
			// Shift turns in steps of fifteen degrees.
			rot = float32(round(rot/15)) * 15
		}
		s.recordAnnotDrag()
		s.annots.list[s.moving].rot = normalizeAngle(rot)
	case modeResizeAnnot:
		if s.moving < 0 || s.moving >= len(s.annots.list) || (!s.drag.changed && sp == s.drag.start) {
			return false
		}
		s.recordAnnotDrag()
		s.annots.list[s.moving] = reshape(s.drag.annot, s.drag.grip, sp)
	case modePolyline:
		if s.cur != nil {
			s.cur.to = sp
		}
	case modeDraw:
		if s.cur != nil {
			kind := s.cur.kind()
			if kind.snapEnd && snap && len(s.cur.mosaic().points) == 0 {
				sp, s.guides = snapPoint(sp, s.annotTargets(-1), snapReach)
			}
			if kind.drag != nil {
				kind.drag(s, s.cur, sp)
			}
		}
	default:
		return false
	}
	return true
}

// press starts what the pointer does: a selection, its move or resize, an
// annotation, or a text.
func (s *session) press(o *overlay, ev ui.InputEvent) {
	s.axPick = nil
	if s.active != nil && s.active != o && s.active.text != nil {
		s.commitText(s.active)
		return
	}
	if o.text != nil {
		s.commitText(o)
		return
	}
	sp := o.toScreen(o.ptr)
	right := ev.Button == 1
	if right {
		s.cancel(o)
		return
	}
	if s.pickColor {
		s.takeColor(o)
		return
	}
	if s.windowOnly && !s.hasSel {
		o.trackWindow()
		s.pickWindow(o)
		s.refresh(nil)
		return
	}
	if s.mode == modePolyline {
		s.extendPolyline(sp, ev.Clicks >= 2)
		s.refresh(o)
		return
	}
	inside := s.hasSel && s.sel.contains(sp)
	if inside && s.tool == toolRedact {
		s.startStroke(sp)
		return
	}
	if hasRedaction(s.annots.list) {
		s.flash("打码后可输出或补画遮挡（⇧R）；撤销打码可继续编辑。")
		return
	}
	if s.project != nil && s.tool == toolSelect && s.gripAt(sp) >= 0 {
		s.startAnnotDrag(s.gripAt(sp), sp, modeRotateAnnot)
		return
	}

	if !inside {
		if s.project != nil {
			s.annots.selectAt(-1)
			return
		}
		// A new selection, from here: the window under the first click
		// is what a click without a drag picks.
		if s.hasSel {
			s.resetSelection()
		}
		s.controlPick = nil
		o.trackWindow()
		s.mode = modeDragSel
		s.drag.start = sp
		s.drag.precise = false
		s.sel = box{X: sp.X, Y: sp.Y}
		s.guides = nil
		return
	}

	if index, grip := s.editGripAt(sp); index >= 0 && ev.Mods&ui.Alt == 0 {
		s.startAnnotDrag(index, sp, modeResizeAnnot)
		s.drag.grip = grip
		return
	}
	if h := selectionHandle(s.sel, sp); h != handleNone && s.project == nil && !s.region.fixed() && s.tool != toolPolyline {
		s.mode = modeResizeSel
		s.handle = h
		s.drag.start = sp
		s.drag.sel = s.sel
		return
	}

	if s.tool == toolSelect {
		// A double click on a text changes it, and one elsewhere inside the
		// selection copies, as Snipaste does.
		hitAnnot := s.annots.lastAt(sp)
		if ev.Clicks >= 2 {
			if hitAnnot >= 0 && s.annots.list[hitAnnot].tool.textTool() {
				s.editText(o, hitAnnot)
				return
			}
			s.copyAndClose()
			return
		}
		// A drag that starts on the grip above an annotation turns it around
		// its center; one that starts on the annotation moves it; one that
		// starts on the rest of the selection moves the selection.
		if i := s.gripAt(sp); i >= 0 {
			s.startAnnotDrag(i, sp, modeRotateAnnot)
			return
		}
		if hitAnnot >= 0 {
			s.startAnnotDrag(hitAnnot, sp, modeMoveAnnot)
			s.drag.duplicate = ev.Mods&ui.Alt != 0
			s.refresh(o)
			return
		}
		s.annots.selectAt(-1)
		if s.project != nil {
			return
		}
		s.mode = modeMoveSel
		s.drag.start = sp
		s.drag.sel = s.sel
		return
	}
	if s.tool == toolEraser {
		if i := s.annots.lastAt(sp); i >= 0 {
			s.annots.removeAt(i)
		}
		s.mode = modeIdle
		return
	}
	if !s.tool.drawable() {
		return
	}
	if s.tool.textTool() {
		o.text = &textEdit{pos: o.ptr, editing: -1, tool: s.tool}
		s.mode = modeText
		return
	}
	s.startStroke(sp)
}

// release finishes what the press began.
func (s *session) release(o *overlay) {
	defer s.refresh(nil)
	sp := o.toScreen(o.ptr)
	switch s.mode {
	case modeDragSel:
		b := boxBetween(s.drag.start, sp)
		if !s.region.fixed() && !s.drag.precise && b.W < 3 && b.H < 3 {
			// A click rather than a drag: the control or the window under
			// it, if any, is what the user meant.
			s.mode = modeIdle
			if !o.hasHover || !o.hover.contains(sp) {
				o.trackWindow()
			}
			s.pickWindow(o)
			return
		}
		// Finish with the same constrained geometry the drag preview showed.
		// A plain box here used to discard Shift, Alt and snapping on release.
		s.updateDrag(o)
		s.hasSel = !s.sel.empty()
		s.mode = modeIdle
		s.tool = toolSelect
		s.guides = nil
	case modeMoveSel, modeResizeSel, modeMoveAnnot, modeRotateAnnot, modeResizeAnnot:
		editing := s.mode == modeMoveAnnot || s.mode == modeRotateAnnot || s.mode == modeResizeAnnot
		if editing {
			s.updateDrag(o)
		}
		if editing && s.drag.changed {
			s.rebakeEffect(s.moving)
		}
		s.mode = modeIdle
		s.moving = -1
		s.guides = nil
	case modeDraw:
		s.updateDrag(o)
		s.finishStroke()
		s.mode = modeIdle
		s.guides = nil
	}
}

// cancel goes back one step: the tool, the annotations, the selection, then
// the capture itself.
func (s *session) cancel(o *overlay) {
	s.axPick = nil
	switch {
	case o.text != nil:
		o.text = nil
		s.mode = modeIdle
		o.focus.Focus()
	case (s.mode == modeDraw || s.mode == modePolyline) && s.cur != nil:
		s.cur = nil
		s.mode = modeIdle
		s.guides = nil
	case s.tool != toolSelect:
		s.useTool(toolSelect)
	case s.annots.selected() >= 0:
		s.annots.selectAt(-1)
	case s.project != nil || s.pickColor:
		s.close()
	case s.hasSel:
		s.controlPick = nil
		s.resetSelection()
		o.trackWindow()
	default:
		s.close()
	}
}

// editText opens the editor on the text annotation at i.
func (s *session) editText(o *overlay, i int) {
	if i < 0 || i >= len(s.annots.list) {
		return
	}
	a := s.annots.list[i]
	text := a.text()
	s.annots.selectAt(i)
	o.text = &textEdit{pos: o.toView(a.from), value: text.value, editing: i, tool: a.tool}
	s.mode = modeText
	o.focus.Focus()
}

// commitText ends the text being typed, adding it as an annotation when it
// has anything to say.
func (s *session) commitText(o *overlay) {
	t := o.text
	o.text = nil
	s.mode = modeIdle
	o.focus.Focus()
	if t == nil {
		return
	}
	defer s.refresh(o)
	if t.editing >= 0 && t.editing < len(s.annots.list) {
		// The text that was there: changed in place, or gone when the user
		// emptied it.
		if t.value == "" {
			s.annots.removeAt(t.editing)
			return
		}
		mark := &s.annots.list[t.editing]
		if text := mark.text(); text.value != t.value {
			s.annots.begin()
			text.value = t.value
			mark.data = text
		}
		return
	}
	if t.value == "" {
		return
	}
	kind := t.tool
	if !kind.textTool() {
		kind = toolText
	}
	at := o.toScreen(t.pos)
	s.annots.add(annot{
		tool:  kind,
		color: s.color,
		width: s.width,
		from:  at,
		to:    at,
		data:  textMark{value: t.value, size: s.fontSize},
	})
}

// key handles a key of the capture.
func (s *session) key(o *overlay, ev ui.InputEvent) bool {
	s.axPick = nil
	if o.text != nil {
		switch ev.Key {
		case ui.KeyEscape:
			o.text = nil
			s.mode = modeIdle
			o.focus.Focus()
			return true
		case ui.KeyEnter:
			if ev.Mods&ui.Cmd != 0 {
				s.commitText(o)
				return true
			}
		}
		return false // let the text area have it
	}
	caps := ev.Mods&ui.Cmd != 0
	shift := ev.Mods&ui.Shift != 0
	defer s.refresh(o)
	if s.mode == modePolyline {
		switch ev.Key {
		case ui.KeyEnter:
			s.commitPolyline()
		case ui.KeyEscape:
			s.cancel(o)
		}
		return true
	}
	if !s.pickColor && s.project == nil && ev.Mods == 0 && (ev.Key == ui.KeyComma || ev.Key == ui.KeyPeriod) {
		s.stepReplay(o, ev.Key == ui.KeyComma)
		return true
	}
	if s.replay != nil {
		switch {
		case ev.Key == ui.KeyEscape:
			s.replay = nil
			s.refresh(nil)
		case ev.Key == ui.KeyEnter || caps && ev.Key == ui.KeyC:
			s.copyAndClose()
		case caps && ev.Key == ui.KeyS:
			s.saveAndClose(shift)
		case caps && ev.Key == ui.KeyP:
			s.printSelection()
		case caps && ev.Key == ui.KeyT:
			s.pinAndClose()
		}
		return true
	}
	if s.cursorKey(o, ev) {
		return true
	}
	redacted := hasRedaction(s.annots.list)
	if s.pinned != nil && ev.Key == ui.KeySpace && ev.Mods == 0 {
		s.applyProject("")
		return true
	}
	if s.project == nil && s.captureKey(o, ev) {
		return true
	}
	if s.project == nil && !redacted && (ev.Key == ui.KeyD || ev.PhysicalKey == ui.KeyD) && ev.Mods == ui.Alt {
		s.openDimensions(o)
		return true
	}

	switch ev.Key {
	case ui.KeyEscape:
		s.cancel(o)
		return true
	case ui.KeyEnter:
		if s.scrollIntent {
			s.beginScroll()
		} else {
			s.copyAndClose()
		}
		return true
	case ui.KeyDelete, ui.KeyBackspace:
		if i := s.annots.selected(); s.hasSel && s.mode == modeIdle && s.tool == toolSelect && i >= 0 {
			s.annots.removeAt(i)
		}
		return true
	case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
		if s.project == nil && ev.Mods == ui.Alt && s.mode == modeIdle && (ev.Key == ui.KeyUp || ev.Key == ui.KeyDown) {
			step := 1
			if ev.Key == ui.KeyDown {
				step = -1
			}
			s.stepControl(o, step)
			return true
		}
		if s.hasSel && s.project == nil && !redacted {
			s.nudge(ev.Key, caps, shift)
		}
		return true
	}
	if ev.Mods == ui.Cmd|ui.Alt && (ev.Key == ui.KeyR || ev.PhysicalKey == ui.KeyR) {
		s.understand()
		return true
	}
	if caps {
		switch ev.Key {
		case ui.KeyC:
			if shift {
				s.copyMark()
			} else {
				s.copyAndClose()
			}
			return true
		case ui.KeyV:
			if shift && !redacted {
				s.pasteMark()
			}
			return true
		case ui.KeyS:
			s.saveAndClose(shift)
			return true
		case ui.KeyP:
			s.printSelection()
			return true
		case ui.KeyT:
			if s.pinned == nil {
				s.pinAndClose()
			}
			return true
		case ui.KeyR:
			if s.hasSel {
				if shift {
					s.assistImage(nil)
				} else {
					s.recognize()
				}
			}
			return true
		case ui.KeyL:
			s.beginScroll()
			return true
		case ui.KeyZ:
			s.undo(shift)
			return true
		case ui.KeyA:
			if s.project == nil && !redacted {
				s.selectDisplay(o)
			}
			return true
		}
	}
	if s.hasSel {
		if ev.Key == ui.KeyR && ev.Mods == ui.Shift {
			s.useTool(toolRedact)
			s.flash("拖动补画不透明遮挡 · ⌘Z 撤销")
			return true
		}
		if redacted {
			return true
		}
		switch ev.Key {
		case ui.KeyR:
			s.useTool(toolRect)
		case ui.KeyO:
			s.useTool(toolEllipse)
		case ui.KeyA:
			s.useTool(toolArrow)
		case ui.KeyP:
			s.useTool(toolPen)
		case ui.KeyH:
			s.useTool(toolMarker)
		case ui.KeyT:
			s.useTool(toolText)
		case ui.KeyM:
			s.useTool(toolMosaic)
		case ui.KeyN:
			s.useTool(toolNumber)
		case ui.KeyE:
			s.useTool(toolEraser)
		case ui.KeyL:
			s.useTool(toolLine)
		case ui.KeyK:
			s.useTool(toolPolyline)
		case ui.KeyG:
			s.useTool(toolBlur)
		case ui.KeyJ:
			s.useTool(toolLens)
		case ui.KeyB:
			s.useTool(toolSticker)
			s.flash("选择贴纸图标后点按放置，或拖动设定大小")
		case ui.KeyY:
			s.useTool(toolWatermark)
			s.flash("点击放置文字水印 · ⌘Enter 确认")
		case ui.KeyI:
			s.useTool(toolRepair)
			s.flash("点按或框选要擦除的文字、条码或显著物体")
		case ui.KeyC:
			if s.project != nil {
				return true
			}
			// The color under the pointer, as the loupe shows it.
			pixel := o.cursorPixel()
			value := o.shot.Image.RGBAAt(pixel.X, pixel.Y)
			s.lastCopy = "#" + hex2(value.R) + hex2(value.G) + hex2(value.B)
			s.flash("已复制颜色 " + s.lastCopy)
			mygo.Clipboard.WriteText(s.lastCopy)
			return true
		default:
			return true
		}
		return true
	}
	return true
}

// nudge moves or resizes the selection with the arrows: alone an arrow
// grows the selection toward the edge it points at, keeping the opposite
// one where it is, with Shift by ten points; with Command the selection
// moves that way instead.
func (s *session) nudge(key ui.Key, move, big bool) {
	step := float32(1)
	if big {
		step = 10
	}
	dx, dy := float32(0), float32(0)
	switch key {
	case ui.KeyLeft:
		dx = -step
	case ui.KeyRight:
		dx = step
	case ui.KeyUp:
		dy = -step
	case ui.KeyDown:
		dy = step
	}
	if move || s.region.fixed() {
		if next := s.sel.shifted(dx, dy).clamp(s.area()); s.regionVisible(next) {
			s.sel = next
		}
		return
	}
	b := s.sel
	switch {
	case dx < 0:
		// The left edge goes further left.
		b.X += dx
		b.W -= dx
	case dx > 0:
		b.W += dx
	}
	switch {
	case dy < 0:
		b.Y += dy
		b.H -= dy
	case dy > 0:
		b.H += dy
	}
	if b.W >= 1 && b.H >= 1 {
		if s.region.ratio > 0 {
			s.sel = fitRatio(b, s.area(), s.region.ratio)
		} else {
			s.sel = b.clamp(s.area())
		}
	}
}

func (e *editor) useTool(next tool) {
	if next != e.tool && next.drawable() {
		e.color = e.colors[next]
		if e.color.A == 0 {
			e.color = e.effectivePalette()[0]
			if next == toolWatermark {
				e.color = ui.RGBA(20, 22, 25, 0.5)
			}
		}
	}
	e.tool = next
	e.annots.selectAt(-1)
}

func (e *editor) undo(redo bool) {
	if e.mode != modeIdle {
		return
	}
	if redo {
		e.annots.redo()
	} else {
		e.annots.undo()
	}
}
