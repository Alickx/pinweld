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
		if o.tb.hover >= 0 && !o.tb.panel.contains(o.ptr) {
			o.tb.hover = -1 // the pointer left the toolbar
		}
		o.trackWindow()
		o.dragging()
		return true
	case ui.InputPointerDown:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.press(ev)
		return true
	case ui.InputPointerUp:
		o.ptr = pt{X: ev.X, Y: ev.Y}
		o.mods = ev.Mods
		o.release(ev)
		return true
	case ui.InputKeyDown:
		return o.key(ev)
	case ui.InputScroll, ui.InputZoom:
		return true
	}
	return false
}

// dragging follows the pointer while something is being dragged. Every
// overlay can take the move, which is how a drag that leaves the window it
// began in keeps going on the next: the selection is in screen points.
func (o *overlay) dragging() {
	sp := o.toScreen(o.ptr)
	switch o.mode {
	case modeDragSel:
		// The corner under the pointer is what a new region snaps: the
		// corner it came from stays where the drag began.
		end := sp
		if o.snap {
			end, o.guides = snapPoint(sp, o.dragTargets(), snapReach)
		} else {
			o.guides = nil
		}
		o.sel = draggedRegion(o.drag.start, end, o.mods).clamp(o.sess.area())
		o.sess.refresh(o)
	case modeMoveSel:
		next := o.drag.sel.shifted(sp.X-o.drag.start.X, sp.Y-o.drag.start.Y)
		next, o.guides = snappedBox(next, o.dragTargets(), o.snap)
		o.sel = next.clamp(o.sess.area())
		o.sess.refresh(o)
	case modeResizeSel:
		// A grip snaps the edges it drags, so the pointer is what snaps.
		p := sp
		if o.snap {
			p, o.guides = snapPoint(p, o.dragTargets(), snapReach)
		} else {
			o.guides = nil
		}
		next := resizeSelection(o.drag.sel, o.handle, p)
		if o.mods&ui.Shift != 0 {
			next = keepAspect(o.drag.sel, next, o.handle)
		}
		o.sel = next.clamp(o.sess.area())
		o.sess.refresh(o)
	case modeMoveAnnot:
		if o.moving < 0 || o.moving >= len(o.annots.list) {
			return
		}
		// From the annotation as the press found it, so that the moves
		// that come in order do not add up.
		next := o.drag.annot.moved(sp.X-o.drag.start.X, sp.Y-o.drag.start.Y)
		next, o.guides = snappedAnnot(next, o.annotTargets(o.moving), o.snap)
		o.annots.list[o.moving] = next
	case modeRotateAnnot:
		if o.moving < 0 || o.moving >= len(o.annots.list) {
			return
		}
		base := o.drag.annot
		rot := base.rot + angleTo(base.center(), sp) - o.drag.angle
		if o.mods&ui.Shift != 0 {
			// Shift turns in steps of fifteen degrees.
			rot = float32(round(rot/15)) * 15
		}
		o.annots.list[o.moving].rot = normalizeAngle(rot)
	case modeDraw:
		if o.cur == nil {
			return
		}
		switch o.cur.tool {
		case toolPen, toolMarker:
			last := o.cur.pts[len(o.cur.pts)-1]
			if dist(last, sp) >= 1.2 {
				o.cur.pts = append(o.cur.pts, sp)
			}
		case toolNumber, toolText:
			// A click, not a drag.
		default:
			to := sp
			if o.snap {
				to, o.guides = snapPoint(to, o.annotTargets(-1), snapReach)
			}
			o.cur.to = to
		}
	}
}

// press starts what the pointer does: a selection, its move or resize, an
// annotation, or a text.
func (o *overlay) press(ev ui.InputEvent) {
	if o.text != nil {
		o.commitText()
		return
	}
	sp := o.toScreen(o.ptr)
	right := ev.Button == 1
	if right {
		o.cancel()
		return
	}
	inside := o.hasSel && o.sel.contains(sp)

	if !o.hasSel || !inside {
		// A new selection, from here: the window under the first click
		// is what a click without a drag picks.
		if o.hasSel && !inside {
			o.resetSelection()
		}
		o.trackWindow()
		o.mode = modeDragSel
		o.drag.start = sp
		o.sel = box{X: sp.X, Y: sp.Y}
		o.guides = nil
		return
	}

	if h := selectionHandle(o.sel, sp); h != handleNone {
		o.mode = modeResizeSel
		o.handle = h
		o.drag.start = sp
		o.drag.sel = o.sel
		return
	}

	if o.tool == toolSelect {
		// A double click on a text changes it, and one elsewhere inside the
		// selection copies, as Snipaste does.
		hitAnnot := o.annots.lastAt(sp)
		if ev.Clicks >= 2 {
			if hitAnnot >= 0 && o.annots.list[hitAnnot].tool == toolText {
				o.editText(hitAnnot)
				return
			}
			o.copyAndClose()
			return
		}
		// A drag that starts on the grip above an annotation turns it around
		// its center; one that starts on the annotation moves it; one that
		// starts on the rest of the selection moves the selection.
		if i := o.gripAt(sp); i >= 0 {
			o.startRotate(i, sp)
			return
		}
		if hitAnnot >= 0 {
			if ev.Mods&ui.Alt != 0 {
				o.startRotate(hitAnnot, sp)
				return
			}
			o.annots.begin()
			o.moving = hitAnnot
			o.drag.start = sp
			o.drag.annot = o.annots.list[hitAnnot]
			o.mode = modeMoveAnnot
			return
		}
		o.mode = modeMoveSel
		o.drag.start = sp
		o.drag.sel = o.sel
		return
	}
	if o.tool == toolEraser {
		if i := o.annots.lastAt(sp); i >= 0 {
			o.annots.removeAt(i)
		}
		o.mode = modeIdle
		return
	}
	if !o.tool.drawable() {
		return
	}
	if o.tool == toolText {
		o.text = &textEdit{pos: o.ptr, editing: -1}
		o.mode = modeText
		return
	}
	a := annot{tool: o.tool, color: o.color, width: o.width, from: sp, to: sp, fontSize: o.fontSize}
	switch o.tool {
	case toolPen, toolMarker:
		a.pts = []pt{sp}
	case toolNumber:
		a.num = o.annots.nextNumber()
	}
	o.cur = &a
	o.guides = nil
	o.mode = modeDraw
}

// release finishes what the press began.
func (o *overlay) release(ev ui.InputEvent) {
	// Every overlay shows the same selection: all of them redraw once it
	// settles, with the toolbar that follows it.
	defer o.sess.refresh(nil)
	sp := o.toScreen(o.ptr)
	switch o.mode {
	case modeDragSel:
		b := boxBetween(o.drag.start, sp)
		if b.W < 3 || b.H < 3 {
			// A click rather than a drag: the control or the window under
			// it, if any, is what the user meant.
			o.mode = modeIdle
			if o.hasHover {
				o.sel = o.hover
				if !o.hoverCtrl.empty() {
					o.sel = o.hoverCtrl
				} else if ctrl, _, ok := o.controlUnder(sp); ok {
					o.sel = ctrl
				}
				o.sel = o.sel.clamp(o.sess.area())
				o.hasSel = true
				o.tool = toolSelect
				o.trackWindow()
				return
			}
			o.sel = box{}
			o.hasSel = false
			return
		}
		// Finish with the same constrained geometry the drag preview showed.
		// A plain box here used to discard Shift, Alt and snapping on release.
		o.dragging()
		o.hasSel = true
		o.mode = modeIdle
		o.tool = toolSelect
		o.guides = nil
	case modeMoveSel, modeResizeSel, modeMoveAnnot, modeRotateAnnot:
		if o.mode == modeMoveAnnot {
			// The pixels under a mosaic after a move are not the ones it
			// began on, so its picture is taken again where it is now.
			o.rebakeMosaic(o.moving)
		}
		o.mode = modeIdle
		o.moving = -1
		o.guides = nil
	case modeDraw:
		o.finishStroke()
		o.mode = modeIdle
		o.guides = nil
	}
}

// cancel goes back one step: the tool, the annotations, the selection, then
// the capture itself.
func (o *overlay) cancel() {
	switch {
	case o.text != nil:
		o.text = nil
		o.mode = modeIdle
		o.focus.Focus()
	case o.mode == modeDraw && o.cur != nil:
		o.cur = nil
		o.mode = modeIdle
	case o.tool != toolSelect:
		o.tool = toolSelect
	case o.hasSel:
		o.resetSelection()
	default:
		o.sess.close()
	}
}

// editText opens the editor on the text annotation at i.
func (o *overlay) editText(i int) {
	if i < 0 || i >= len(o.annots.list) {
		return
	}
	a := o.annots.list[i]
	o.text = &textEdit{pos: o.toView(a.from), value: a.text, editing: i}
	o.color = a.color
	o.fontSize = a.fontSize
	o.mode = modeText
	o.focus.Focus()
}

// commitText ends the text being typed, adding it as an annotation when it
// has anything to say.
func (o *overlay) commitText() {
	t := o.text
	o.text = nil
	o.mode = modeIdle
	o.focus.Focus()
	if t == nil {
		return
	}
	if t.editing >= 0 && t.editing < len(o.annots.list) {
		// The text that was there: changed in place, or gone when the user
		// emptied it.
		if t.value == "" {
			o.annots.removeAt(t.editing)
			return
		}
		o.annots.begin()
		o.annots.list[t.editing].text = t.value
		return
	}
	if t.value == "" {
		return
	}
	at := o.toScreen(t.pos)
	o.annots.add(annot{
		tool:     toolText,
		color:    o.color,
		width:    o.width,
		from:     at,
		to:       at,
		text:     t.value,
		fontSize: o.fontSize,
	})
}

// key handles a key of the capture.
func (o *overlay) key(ev ui.InputEvent) bool {
	if o.text != nil {
		switch ev.Key {
		case ui.KeyEscape:
			o.text = nil
			o.mode = modeIdle
			o.focus.Focus()
			return true
		case ui.KeyEnter:
			if ev.Mods&ui.Cmd != 0 {
				o.commitText()
				return true
			}
		}
		return false // let the text area have it
	}
	caps := ev.Mods&ui.Cmd != 0
	shift := ev.Mods&ui.Shift != 0

	switch ev.Key {
	case ui.KeyEscape:
		o.cancel()
		return true
	case ui.KeyEnter:
		if o.hasSel {
			o.copyAndClose()
		}
		return true
	case ui.KeyDelete, ui.KeyBackspace:
		if o.hasSel && o.annots.canUndo() {
			o.annots.undo()
		}
		return true
	case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
		if o.hasSel {
			o.nudge(ev.Key, caps, shift)
		}
		return true
	}
	if caps {
		switch ev.Key {
		case ui.KeyC:
			if o.hasSel {
				o.copyAndClose()
			}
			return true
		case ui.KeyS:
			if o.hasSel {
				o.saveAndClose()
			}
			return true
		case ui.KeyT:
			if o.hasSel {
				o.pinAndClose()
			}
			return true
		case ui.KeyR:
			if o.hasSel {
				o.recognize()
			}
			return true
		case ui.KeyZ:
			if shift {
				o.annots.redo()
			} else {
				o.annots.undo()
			}
			return true
		case ui.KeyA:
			o.selectAll()
			return true
		}
	}
	if o.hasSel {
		switch ev.Key {
		case ui.KeyR:
			o.tool = toolRect
		case ui.KeyO:
			o.tool = toolEllipse
		case ui.KeyA:
			o.tool = toolArrow
		case ui.KeyP:
			o.tool = toolPen
		case ui.KeyH:
			o.tool = toolMarker
		case ui.KeyT:
			o.tool = toolText
		case ui.KeyM:
			o.tool = toolMosaic
		case ui.KeyN:
			o.tool = toolNumber
		case ui.KeyE:
			o.tool = toolEraser
		case ui.KeyC:
			// The color under the pointer, as the loupe shows it.
			x, y := int(round(o.ptr.X+o.pos.X)), int(round(o.ptr.Y+o.pos.Y))
			r8, g8, b8, _ := o.shot.At(image.Pt(x, y))
			o.lastCopy = "#" + hex2(r8) + hex2(g8) + hex2(b8)
			o.flash("已复制颜色 " + o.lastCopy)
			mygo.Clipboard.WriteText(o.lastCopy)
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
func (o *overlay) nudge(key ui.Key, move, big bool) {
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
		o.sel = o.sel.shifted(dx, dy).clamp(o.sess.area())
		return
	}
	b := o.sel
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
		o.sel = b.clamp(o.sess.area())
	}
}

// selectAll selects the whole display the overlay shows.
func (o *overlay) selectAll() {
	o.sel = o.viewArea()
	o.hasSel = true
	o.mode = modeIdle
	o.tool = toolSelect
}

// toolbarInput handles clicks on the toolbar.
func (o *overlay) toolbarInput(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerMove:
		o.ptr, o.ptrKnown = pt{X: ev.X + o.tb.panel.X, Y: ev.Y + o.tb.panel.Y}, true
		o.tb.hover = -1
		for i, it := range o.tb.items {
			if it.b.inset(-1).contains(o.ptr) {
				o.tb.hover = i
				break
			}
		}
		return true
	case ui.InputPointerDown:
		item, ok := o.tb.itemAt(pt{X: ev.X + o.tb.panel.X, Y: ev.Y + o.tb.panel.Y})
		if ok && item.enabled {
			o.act(item)
		}
		return true
	case ui.InputPointerUp:
		return true
	}
	return false
}

// act runs a toolbar button.
func (o *overlay) act(it tbItem) {
	if !it.enabled {
		return
	}
	switch it.action {
	case actTool:
		o.tool = it.tool
		if it.tool != toolEraser && it.tool != toolSelect {
			o.flash(it.tool.label() + "：在选区内拖动")
		}
	case actColor:
		o.color = it.swatch
	case actWidth:
		o.width = it.width
	case actFont:
		o.fontSize = it.size
	case actMosaic:
		o.block = int(it.size)
	case actCorner:
		o.corner = it.size
	case actSnap:
		o.snap = !o.snap
	case actUndo:
		o.annots.undo()
	case actRedo:
		o.annots.redo()
	case actCopy:
		o.copyAndClose()
	case actSave:
		o.saveAndClose()
	case actPin:
		o.pinAndClose()
	case actRecognize:
		o.recognize()
	case actClose:
		o.cancel()
	}
}
