package app

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// flash shows a line at the bottom of the window for a moment.
func (e *editor) flash(msg string) {
	e.hint = msg
	e.hintAt = time.Now()
}

// toolHint returns the status bar hint when switching to a tool via shortcut or
// toolbar button, keeping both entry points consistent.
func (s *session) toolHint(kind tool, generic bool) string {
	keys := s.app.keys()
	switch kind {
	case toolRedact:
		return "拖动补画不透明遮挡 · " + keys.keyHint("privacy") + " 自动识别 · " + keys.keyHint("undo") + " 撤销"
	case toolSticker:
		return "选择贴纸图标后点按放置，或拖动设定大小"
	case toolText:
		return "拖框确定初始字号和方向 · " + keys.keyHint("confirm-text") + " 确认文字"
	case toolWatermark:
		return "在工具栏输入水印文字并调节透明度，实时铺满整图"
	case toolRepair:
		return "点按或框选要擦除的文字、条码或显著物体"
	case toolSelect, toolEraser:
		return ""
	default:
		if generic {
			return kind.label() + "：在选区内拖动"
		}
		return ""
	}
}

// input handles the pointer and the keys of the capture.
func (o *overlay) input(ev ui.InputEvent) bool {
	if o.sess.tabletInk != nil {
		switch ev.Kind {
		case ui.InputKeyDown:
			if o.sess.app.keys().shortcutAction(scopeCapture, ev) == "cancel" {
				o.sess.tabletInk.endTabletInk(false)
			}
			return true
		case ui.InputPointerDown, ui.InputPointerMove, ui.InputPointerUp, ui.InputScroll, ui.InputCommand:
			return true // the native contact already owns the stroke
		}
	}
	if o.sess.blurBusy {
		if ev.Kind == ui.InputKeyDown && o.sess.app.keys().shortcutAction(scopeText, ev) == "cancel" {
			if o.sess.cancelPendingNumericEffect() {
				o.sess.flash("已取消高斯模糊更新。")
				o.sess.refresh(nil)
				return true
			}
			o.sess.ocrSequence++
			o.sess.blurBusy = false
			o.sess.flash("已取消本机分析。")
			o.sess.refresh(nil)
		}
		return true
	}
	if o.sess.dimensions != nil {
		if ev.Kind == ui.InputKeyDown && o.sess.app.keys().shortcutAction(scopeText, ev) == "cancel" {
			o.sess.closeDimensions()
		}
		return true
	}
	if o.sess.textResize != nil && o.sess.handleTextResize(ev, o.toScreen(pt{X: ev.X, Y: ev.Y}), o) {
		return true
	}
	if o.sess.numDrag != nil {
		switch ev.Kind {
		case ui.InputPointerMove:
			owner := o.sess.numDrag.owner
			x := ev.X
			if owner != nil && owner != o {
				x = ev.X + o.origin().X - owner.origin().X
			}
			o.sess.updateNumericDrag(owner, x, ev.Mods)
			return true
		case ui.InputPointerUp:
			owner := o.sess.numDrag.owner
			x := ev.X
			if owner != nil && owner != o {
				x = ev.X + o.origin().X - owner.origin().X
			}
			o.sess.finishNumericDrag(owner, x, ev.Mods, ev.Canceled)
			return true
		case ui.InputPointerDown:
			return true
		}
	}
	if o.sess.numEdit != nil {
		switch ev.Kind {
		case ui.InputPointerDown:
			// Clicking canvas outside the inline numeric TextInput settles the edit
			// without accidentally starting a stroke or moving the selection.
			o.sess.numEdit.closeIntent = closeCommit
			o.sess.numEdit.afterAction = nil
			o.sess.refresh(o.sess.numEdit.owner)
			return true
		case ui.InputPointerUp:
			return true
		case ui.InputPointerMove:
			o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
			return true
		case ui.InputKeyDown:
			if ev.Key == ui.KeyEscape {
				o.sess.finishNumericEdit("", false, false)
				return true
			}
			if ev.Key == ui.KeyEnter {
				o.sess.finishNumericEdit(o.sess.numEdit.draft, true, true)
				return true
			}
			return false
		case ui.InputCommand:
			return false
		}
	}
	if o.wmInputFocused {
		switch ev.Kind {
		case ui.InputPointerDown:
			o.blurWatermarkInput()
			o.sess.refresh(nil)
			return true
		case ui.InputPointerUp:
			return true
		case ui.InputPointerMove:
			o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
			return true
		case ui.InputKeyDown:
			if ev.Key == ui.KeyEscape || ev.Key == ui.KeyEnter {
				o.setWatermarkText(o.watermark.Text)
				o.blurWatermarkInput()
				o.sess.refresh(nil)
				return true
			}
			return false
		case ui.InputCommand:
			return false
		}
	}
	if o.sess.replay != nil && ev.Kind != ui.InputKeyDown {
		return true
	}
	switch ev.Kind {
	case ui.InputPointerMove:
		if o.sess.drawingPressureStroke() && ev.Pointer != ui.PointerPen {
			return true
		}
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.penPressure = 0
		if ev.Pointer == ui.PointerPen {
			o.penPressure = ev.Pressure
		}
		o.precise = false
		o.trackWindow()
		o.sess.dragging(o)
		return true
	case ui.InputPointerDown:
		if o.sess.drawingPressureStroke() && ev.Pointer != ui.PointerPen {
			return true
		}
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.precise = false
		o.sess.press(o, ev)
		return true
	case ui.InputPointerUp:
		pressureStroke := o.sess.drawingPressureStroke()
		if pressureStroke && !ev.Canceled && ev.Button != 0 {
			return true
		}
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.penPressure = 0 // Use the last contact pressure for the final point.
		if ev.Canceled && o.mode == modeDraw && o.cur != nil && (o.cur.tool == toolText || pressureStroke) {
			o.sess.cancel(o)
			o.sess.refresh(o)
			return true
		}
		o.sess.release(o)
		return true
	case ui.InputKeyDown:
		return o.sess.key(o, ev)
	case ui.InputCommand:
		// The Edit menu of the system takes Cmd+C, Cmd+V, Cmd+A and Cmd+Z
		// before the window sees the keys and sends what it did here: on the
		// capture they copy, paste annotations and select the display, unless
		// a text box is typing, where the clipboard and the selection are the
		// text field's.
		if o.text != nil && (ev.Text == "copy" || ev.Text == "paste" || ev.Text == "selectAll") {
			return false
		}
		switch ev.Text {
		case "undo":
			return o.sess.key(o, ui.InputEvent{Key: ui.KeyZ, Mods: ui.Cmd})
		case "redo":
			return o.sess.key(o, ui.InputEvent{Key: ui.KeyZ, Mods: ui.Cmd | ui.Shift})
		case "copy":
			o.sess.copyImageOrMark()
			return true
		case "paste":
			o.sess.paste()
			return true
		case "selectAll":
			o.sess.selectAll(o)
			return true
		}
	case ui.InputScroll:
		if o.sess.project != nil && o.sess.whiteboard {
			if ev.Mods&(ui.Cmd|ui.Ctrl) != 0 && ev.DY != 0 {
				o.sess.zoomBoardAt(o, pt{X: ev.X, Y: ev.Y}, float32(math.Exp(-float64(ev.DY)/180)))
			} else {
				o.sess.panBoardBy(o, ev.DX, ev.DY)
			}
			o.sess.refresh(nil)
		}
		return true
	case ui.InputZoom:
		if o.sess.project != nil && o.sess.whiteboard && ev.Scale > 0 {
			at := o.ptr
			if !o.ptrKnown {
				at = o.boardViewCenter()
			}
			o.sess.zoomBoardAt(o, at, ev.Scale)
			o.sess.refresh(nil)
		}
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
	case modePanBoard:
		zoom := s.boardZoom()
		s.canvas.at = pt{X: s.boardPanAt.X - (o.ptr.X-s.drag.start.X)/zoom, Y: s.boardPanAt.Y - (o.ptr.Y-s.drag.start.Y)/zoom}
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
		if s.drag.annot.tool == toolImage {
			keep := o.mods&ui.Shift != 0 && s.drag.grip%2 == 0
			s.annots.list[s.moving] = reshapeImage(s.drag.annot, s.drag.grip, sp, keep)
		} else {
			s.annots.list[s.moving] = reshape(s.drag.annot, s.drag.grip, sp)
		}
	case modePolyline:
		if s.cur != nil {
			s.cur.to = sp
		}
	case modeDraw:
		if s.cur != nil {
			if pen, ok := s.cur.data.(penStroke); ok {
				s.cur.data = pen.dragged(sp, o.penPressure)
				return true
			}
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
	s.flushPendingNumericScroll()
	if o.boardStyleOpen {
		o.boardStyleOpen = false
		s.refresh(o)
		return
	}
	if s.editingText() != nil {
		s.active.queueTextFinish(nil)
		return
	}
	if s.active != nil && s.active != o && s.active.text != nil {
		s.commitText(s.active)
		return
	}
	if o.text != nil {
		s.commitText(o)
		return
	}
	sp := o.toScreen(o.ptr)
	if s.project != nil && s.whiteboard && ev.Button == 2 {
		s.canvas.zoom = s.boardZoom()
		s.boardPanAt = s.canvas.at
		s.drag.start = o.ptr
		s.mode = modePanBoard
		return
	}
	right := ev.Button == 1
	if right {
		if s.moreOpen {
			s.moreOpen = false
			s.refresh(nil)
			return
		}
		s.cancel(o)
		return
	}
	if s.moreOpen {
		s.moreOpen = false
	}
	if s.pickColor {
		s.takeColor(o)
		return
	}
	if s.windowOnly && !s.hasSel {
		o.trackWindow()
		s.pickHovered(o)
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
		s.drag.pick = s.hoverPick(o)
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
		// selection copies the region.
		hitAnnot := s.annots.lastAt(sp)
		if ev.Clicks >= 2 {
			if hitAnnot >= 0 {
				if s.annots.list[hitAnnot].tool.textTool() {
					s.editText(o, hitAnnot)
				}
				return
			}
			if s.project != nil {
				// A double click on the empty part of a board shows all of
				// it, rather than copying the board away.
				s.fitBoard()
				s.flash("白板已适应窗口")
				s.refresh(o)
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
	if s.tool == toolWatermark {
		o.focus.Focus()
		return
	}
	if s.tool == toolText {
		if s.selectTextAt(o, sp, ev.Clicks >= 2) {
			return
		}
		s.annots.selectAt(-1)
		s.startStroke(sp)
		s.refresh(o)
		return
	}
	s.startStroke(sp)
	if ev.Button == 0 && ev.Pointer == ui.PointerPen && windowsPressureBrush(s.tool) {
		s.cur.data = penStroke{points: s.cur.points(), pressure: []float32{pressureSample(ev.Pressure, 0.5)}}
	}
}

func (s *session) selectTextAt(o *overlay, at pt, open bool) bool {
	for index := len(s.annots.list) - 1; index >= 0; index-- {
		mark := s.annots.list[index]
		if mark.tool != toolText || !mark.hit(at) {
			continue
		}
		if open {
			s.editText(o, index)
		} else {
			s.annots.selectAt(index)
		}
		s.refresh(nil)
		return true
	}
	return false
}

// release finishes what the press began.
func (s *session) release(o *overlay) {
	defer s.refresh(nil)
	sp := o.toScreen(o.ptr)
	switch s.mode {
	case modeDragSel:
		b := boxBetween(s.drag.start, sp)
		if !s.region.fixed() && !s.drag.precise && b.W < 3 && b.H < 3 {
			// A click rather than a drag: what the hover showed when the
			// press began is what the user meant.
			s.mode = modeIdle
			s.applyPick(s.drag.pick)
			return
		}
		// Finish with the same constrained geometry the drag preview showed.
		// A plain box here used to discard Shift, Alt and snapping on release.
		s.updateDrag(o)
		s.hasSel = !s.sel.empty()
		s.mode = modeIdle
		s.tool = toolSelect
		s.guides = nil
	case modePanBoard:
		s.mode = modeIdle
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
		if s.cur != nil && s.cur.tool == toolText {
			s.mode = modeIdle
			s.finishTextBox(o)
		} else {
			s.finishStroke()
			s.mode = modeIdle
		}
		s.guides = nil
	}
}

// cancel goes back one step: the tool, the annotations, the selection, then
// the capture itself.
func (s *session) cancel(o *overlay) {
	switch {
	case o.boardStyleOpen:
		o.boardStyleOpen = false
	case s.cancelTextResize():
	case s.cancelNumericDrag():
	case s.cancelNumericEdit(true):
	case s.mode == modePanBoard:
		s.mode = modeIdle
	case s.moreOpen:
		s.moreOpen = false
	case o.text != nil:
		s.clearNumericScroll()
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
	s.annots.selectAt(i)
	s.openTextEditor(o, a, i)
}

// commitText ends the text being typed, adding it as an annotation when it
// has anything to say.
func (s *session) commitText(o *overlay) {
	t := o.text
	if t == nil {
		return
	}
	s.flushPendingNumericScroll()
	s.cancelTextResize()
	s.cancelNumericDrag()
	s.numEdit = nil
	s.clearNumericScroll()
	o.text = nil
	s.mode = modeIdle
	o.focus.Focus()
	defer s.refresh(nil)
	mark := t.updatedMark()
	if t.editing >= 0 {
		if t.editing >= len(s.annots.list) || s.annots.list[t.editing].tool != mark.tool {
			return
		}
		// The text that was there: changed in place, or gone when the user
		// emptied it.
		if t.value == "" {
			s.annots.removeAt(t.editing)
			return
		}
		if !sameTextAnnotation(s.annots.list[t.editing], mark) {
			if t.manualSize {
				s.recordToolNumericMemory(toolText, numFont, mark.text().size)
			}
			s.annots.begin()
			s.annots.list[t.editing] = mark
		}
		s.annots.selectAt(t.editing)
		return
	}
	if t.value != "" {
		s.addMark(mark)
		s.annots.selectAt(len(s.annots.list) - 1)
		if mark.tool == toolText && t.manualSize {
			s.recordToolNumericMemory(toolText, numFont, mark.text().size)
		}
		if text := mark.text(); text.boxed {
			s.fontSize = text.size
			s.manualTextSize = false
		}
	}
}

func sameTextAnnotation(a, b annot) bool {
	x, y := a.text(), b.text()
	x.layout, y.layout = nil, nil
	a.data, b.data = x, y
	return a == b
}

// key handles a key of the capture.
func (s *session) key(o *overlay, ev ui.InputEvent) bool {
	keys := s.app.keys()
	if s.textResize != nil && keys.shortcutAction(scopeText, ev) == "cancel" {
		s.cancelTextResize()
		s.refresh(nil)
		return true
	}
	if s.active != nil && s.active.text != nil {
		o = s.active
	}
	if o.text != nil {
		switch keys.shortcutAction(scopeText, ev) {
		case "cancel":
			s.cancel(o)
			s.refresh(o)
			return true
		case "confirm-text":
			s.commitText(o)
			return true
		}
		return false // let the text area have it
	}
	if s.textResize != nil {
		return true
	}
	action := keys.shortcutAction(scopeCapture, ev)
	defer s.refresh(o)
	if action != "" && action != "cancel" {
		s.moreOpen = false
		s.cancelNumericDrag()
		s.flushPendingNumericScroll()
	}
	if s.mode == modeDraw && s.cur != nil && s.cur.tool == toolText {
		if action == "cancel" {
			s.cancel(o)
		}
		return true
	}
	if s.mode == modePolyline {
		switch action {
		case "confirm":
			s.commitPolyline()
		case "cancel":
			s.cancel(o)
		}
		return true
	}
	if !s.pickColor && s.project == nil && (action == "older" || action == "newer") {
		s.stepReplay(o, action == "older")
		return true
	}
	if s.replay != nil {
		switch action {
		case "cancel":
			s.replay = nil
			s.refresh(nil)
		case "confirm", "copy":
			s.copyAndClose()
		case "save", "quick-save":
			s.saveAndClose(action == "quick-save")
		case "pin":
			s.pinAndClose()
		}
		return true
	}
	if s.boardKey(o, ev, action) {
		return true
	}
	if s.cursorAction(o, action) {
		return true
	}
	redacted := hasRedaction(s.annots.list)
	if s.pinned != nil && action == "apply-project" {
		s.applyProject("")
		return true
	}
	if s.project == nil && s.captureAction(o, action) {
		return true
	}
	switch action {
	case "dimensions":
		if s.project == nil && !redacted {
			s.openDimensions(o)
		}
	case "cancel":
		s.cancel(o)
	case "confirm":
		switch {
		case s.scrollIntent:
			s.beginScroll()
		case s.whiteboard:
			// Enter is the primary action of the capture; on a board it
			// copies what the board shows and leaves the board to go on.
			s.copyBoardImage()
		default:
			s.copyAndClose()
		}
	case "delete-mark", "backspace-mark":
		if i := s.selectedForTool(); s.hasSel && s.mode == modeIdle && i >= 0 {
			s.annots.removeAt(i)
		}
	case "control-parent", "control-child":
		if s.project == nil && s.mode == modeIdle {
			step := 1
			if action == "control-child" {
				step = -1
			}
			s.stepControl(o, step)
		}
	case "understand":
		s.understand()
	case "copy":
		s.copyImageOrMark()
	case "paste-mark":
		s.paste()
	case "save", "quick-save":
		if s.whiteboard {
			s.saveBoard(action == "quick-save")
		} else {
			s.saveAndClose(action == "quick-save")
		}
	case "pin":
		switch {
		case s.whiteboard:
			s.pinBoard()
		case s.pinned == nil:
			s.pinAndClose()
		}
	case "recognize":
		if s.hasSel {
			s.recognize()
		}
	case "privacy":
		if s.hasSel {
			s.assistImage(nil)
		}
	case "scroll":
		s.beginScroll()
	case "undo", "redo":
		s.undo(action == "redo")
	case "select-all":
		s.selectAll(o)
	case "pick-color":
		if s.hasSel && s.project == nil && !redacted && o.shot != nil {
			pixel := o.cursorPixel()
			value := o.shot.Image.RGBAAt(pixel.X, pixel.Y)
			s.lastCopy = "#" + hex2(value.R) + hex2(value.G) + hex2(value.B)
			s.flash("已复制颜色 " + s.lastCopy)
			mygo.Clipboard.WriteText(s.lastCopy)
		}
	default:
		if action == "" || !s.hasSel {
			return true
		}
		if index := slices.Index(captureNudgeKeys[:], action); index >= 0 {
			if s.project == nil && !redacted {
				s.nudge(directionKeys[index], ev.Mods&ui.Cmd != 0, ev.Mods&ui.Shift != 0)
			}
		} else if kind := tool(slices.Index(toolKeys[:], action)); kind > toolSelect {
			s.useTool(kind)
			if msg := s.toolHint(kind, false); msg != "" {
				s.flash(msg)
			}
		}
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
	e.numDrag = nil
	e.numScroll = nil
	e.numEdit = nil
	if next != e.tool {
		e.manualTextSize = false
	}
	if next == toolWatermark {
		e.watermarkOn = true
		wm := e.watermark.normalized()
		if e.colors[toolWatermark].A != 0 {
			wm.Color = e.colors[toolWatermark]
		}
		if e.styles[toolWatermark].FontSize > 0 {
			wm.Size = e.styles[toolWatermark].FontSize
		}
		if e.styles[toolWatermark].FontFamily != "" && wm.Family == "" {
			wm.Family = e.styles[toolWatermark].FontFamily
		}
		e.watermark = wm
		e.color = wm.Color
		e.fontSize = wm.Size
		e.wantWatermarkFocus = strings.TrimSpace(wm.Text) == ""
		e.tool = next
		e.annots.selectAt(-1)
		return
	}
	if next != e.tool && next.drawable() {
		e.color = e.colors[next]
		if e.color.A == 0 {
			e.color = e.effectivePalette()[0]
		}
		mem := e.styles[next]
		if hasStrokeWidth(next) {
			e.width = mem.widthOrDefault()
		}
		if next.textTool() {
			e.fontSize = mem.fontOrDefault()
		}
		if next == toolMosaic {
			e.block = mem.mosaicOrDefault()
		}
		if next == toolBlur {
			e.blurStrength = mem.blurOrDefault()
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
