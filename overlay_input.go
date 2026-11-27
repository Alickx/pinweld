package main

import (
	"image"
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
	switch ev.Kind {
	case ui.InputPointerMove:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.trackWindow()
		o.sess.dragging(o)
		return true
	case ui.InputPointerDown:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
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
	switch s.mode {
	case modeDragSel:
		// The corner under the pointer is what a new region snaps: the
		// corner it came from stays where the drag began.
		end := sp
		if s.snap {
			end, s.guides = snapPoint(sp, s.dragTargets(), snapReach)
		} else {
			s.guides = nil
		}
		s.sel = draggedRegion(s.drag.start, end, o.mods).clamp(s.area())
	case modeMoveSel:
		next := s.drag.sel.shifted(sp.X-s.drag.start.X, sp.Y-s.drag.start.Y)
		next, s.guides = snappedBox(next, s.dragTargets(), s.snap)
		s.sel = next.clamp(s.area())
	case modeResizeSel:
		// A grip snaps the edges it drags, so the pointer is what snaps.
		p := sp
		if s.snap {
			p, s.guides = snapPoint(p, s.dragTargets(), snapReach)
		} else {
			s.guides = nil
		}
		next := resizeSelection(s.drag.sel, s.handle, p)
		if o.mods&ui.Shift != 0 {
			next = keepAspect(s.drag.sel, next, s.handle)
		}
		s.sel = next.clamp(s.area())
	case modeMoveAnnot:
		if s.moving < 0 || s.moving >= len(s.annots.list) || (!s.drag.changed && sp == s.drag.start) {
			return false
		}
		// From the annotation as the press found it, so that the moves
		// that come in order do not add up.
		s.recordAnnotDrag()
		next := s.drag.annot.moved(sp.X-s.drag.start.X, sp.Y-s.drag.start.Y)
		next, s.guides = snappedAnnot(next, s.annotTargets(s.moving), s.snap)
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
	case modeDraw:
		if s.cur != nil {
			kind := s.cur.kind()
			if kind.snapEnd && s.snap && len(s.cur.mosaic().points) == 0 {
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
	inside := s.hasSel && s.sel.contains(sp)

	if !inside {
		// A new selection, from here: the window under the first click
		// is what a click without a drag picks.
		if s.hasSel {
			s.resetSelection()
		}
		o.trackWindow()
		s.mode = modeDragSel
		s.drag.start = sp
		s.sel = box{X: sp.X, Y: sp.Y}
		s.guides = nil
		return
	}

	if h := selectionHandle(s.sel, sp); h != handleNone {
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
			if hitAnnot >= 0 && s.annots.list[hitAnnot].tool == toolText {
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
			if ev.Mods&ui.Alt != 0 {
				s.startAnnotDrag(hitAnnot, sp, modeRotateAnnot)
				return
			}
			s.startAnnotDrag(hitAnnot, sp, modeMoveAnnot)
			return
		}
		s.annots.selectAt(-1)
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
	if s.tool == toolText {
		o.text = &textEdit{pos: o.ptr, editing: -1}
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
		if b.W < 3 || b.H < 3 {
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
		s.hasSel = true
		s.mode = modeIdle
		s.tool = toolSelect
		s.guides = nil
	case modeMoveSel, modeResizeSel, modeMoveAnnot, modeRotateAnnot:
		if s.mode == modeMoveAnnot || s.mode == modeRotateAnnot {
			s.updateDrag(o)
		}
		if s.mode == modeMoveAnnot && s.drag.changed {
			// The pixels under a mosaic after a move are not the ones it
			// began on, so its picture is taken again where it is now.
			s.rebakeMosaic(s.moving)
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
	case s.mode == modeDraw && s.cur != nil:
		s.cur = nil
		s.mode = modeIdle
	case s.tool != toolSelect:
		s.useTool(toolSelect)
	case s.annots.selected() >= 0:
		s.annots.selectAt(-1)
	case s.hasSel:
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
	o.text = &textEdit{pos: o.toView(a.from), value: text.value, editing: i}
	s.color = a.color
	s.fontSize = text.size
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
	at := o.toScreen(t.pos)
	s.annots.add(annot{
		tool:  toolText,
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

	switch ev.Key {
	case ui.KeyEscape:
		s.cancel(o)
		return true
	case ui.KeyEnter:
		s.copyAndClose()
		return true
	case ui.KeyDelete, ui.KeyBackspace:
		if i := s.annots.selected(); s.hasSel && s.mode == modeIdle && s.tool == toolSelect && i >= 0 {
			s.annots.removeAt(i)
		}
		return true
	case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
		if s.hasSel {
			s.nudge(ev.Key, caps, shift)
		}
		return true
	}
	if caps {
		switch ev.Key {
		case ui.KeyC:
			s.copyAndClose()
			return true
		case ui.KeyS:
			s.saveAndClose()
			return true
		case ui.KeyT:
			s.pinAndClose()
			return true
		case ui.KeyR:
			if s.hasSel {
				s.recognize()
			}
			return true
		case ui.KeyZ:
			s.undo(shift)
			return true
		case ui.KeyA:
			s.sel, s.hasSel, s.mode = o.viewArea(), true, modeIdle
			s.useTool(toolSelect)
			return true
		}
	}
	if s.hasSel {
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
		case ui.KeyC:
			// The color under the pointer, as the loupe shows it.
			x, y := int(round(o.ptr.X+o.pos.X)), int(round(o.ptr.Y+o.pos.Y))
			r8, g8, b8, _ := o.shot.At(image.Pt(x, y))
			s.lastCopy = "#" + hex2(r8) + hex2(g8) + hex2(b8)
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
	if move {
		s.sel = s.sel.shifted(dx, dy).clamp(s.area())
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
		s.sel = b.clamp(s.area())
	}
}

func (e *editor) useTool(next tool) {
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
