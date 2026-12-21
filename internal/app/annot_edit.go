package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// boxGrips returns the eight grips of a box, clockwise from its top left:
// four corners with the middle of each side between them, so a frame can be
// resized from its edges as well as its corners.
func boxGrips(b box) []pt {
	c := b.center()
	return []pt{
		{X: b.X, Y: b.Y},
		{X: c.X, Y: b.Y},
		{X: b.maxX(), Y: b.Y},
		{X: b.maxX(), Y: c.Y},
		{X: b.maxX(), Y: b.maxY()},
		{X: c.X, Y: b.maxY()},
		{X: b.X, Y: b.maxY()},
		{X: b.X, Y: c.Y},
	}
}

func shapeGrips(mark annot) []pt {
	switch mark.tool {
	case toolLine, toolArrow:
		return []pt{mark.from, mark.to}
	case toolPolyline:
		return mark.points()
	case toolText:
		if !mark.text().boxed {
			return nil
		}
		// A boxed text keeps its four corners: its own controls resize it.
		corners := geometryBounds(mark).corners()
		return corners[:]
	case toolRect, toolEllipse, toolBlur, toolMosaic, toolPen, toolMarker, toolSticker, toolImage:
		return boxGrips(geometryBounds(mark))
	default:
		return nil
	}
}

// gripResizeBox returns the box that dragging grip of old to local makes.
// Corner grips move two edges, edge grips one.
func gripResizeBox(old box, grip int, local pt) box {
	left, top, right, bottom := old.X, old.Y, old.maxX(), old.maxY()
	switch grip {
	case 0:
		left, top = local.X, local.Y
	case 1:
		top = local.Y
	case 2:
		right, top = local.X, local.Y
	case 3:
		right = local.X
	case 4:
		right, bottom = local.X, local.Y
	case 5:
		bottom = local.Y
	case 6:
		left, bottom = local.X, local.Y
	case 7:
		left = local.X
	}
	return boxBetween(pt{X: left, Y: top}, pt{X: right, Y: bottom})
}

// reshapeBox returns the box a grip drag makes, and keeps old's proportions
// around the opposite corner when keepAspect is set on a corner grip.
func reshapeBox(old box, grip int, local pt, keepAspect bool) box {
	next := gripResizeBox(old, grip, local)
	if !keepAspect || grip%2 != 0 || old.W < 1 || old.H < 1 || next.W < 1 || next.H < 1 {
		return next
	}
	ratio := old.W / old.H
	w, h := next.W, next.H
	if w/h > ratio {
		h = w / ratio
	} else {
		w = h * ratio
	}
	// Anchor at the corner opposite the grip, which does not move.
	fixed := boxGrips(old)[(grip+4)%8]
	if fixed.X == old.X {
		next.X = fixed.X
	} else {
		next.X = fixed.X - w
	}
	if fixed.Y == old.Y {
		next.Y = fixed.Y
	} else {
		next.Y = fixed.Y - h
	}
	next.W, next.H = w, h
	return next
}

func geometryBounds(mark annot) box {
	if points := mark.points(); len(points) > 0 {
		return pointsBox(points)
	}
	if points := mark.mosaic().points; len(points) > 0 {
		return pointsBox(points)
	}
	return boxBetween(mark.from, mark.to)
}

func (e *editor) editGripAt(at pt) (int, int) {
	index := e.annots.selected()
	if index < 0 || e.tool != toolSelect {
		return -1, -1
	}
	mark := e.annots.list[index]
	if mark.tool == toolText && mark.text().boxed {
		return -1, -1 // Boxed text has its own captured input controls.
	}
	local := rotated(at, mark.center(), -mark.rot)
	for grip, vertex := range shapeGrips(mark) {
		if dist(local, vertex) <= 6 {
			return index, grip
		}
	}
	return -1, -1
}

func reshape(mark annot, grip int, at pt) annot {
	center := mark.center()
	local := rotated(at, center, -mark.rot)
	grips := shapeGrips(mark)
	if grip < 0 || grip >= len(grips) {
		return mark
	}
	switch mark.tool {
	case toolLine, toolArrow:
		if grip == 0 {
			mark.from = local
		} else {
			mark.to = local
		}
	case toolPolyline:
		points := slices.Clone(mark.points())
		points[grip] = local
		mark.data, mark.from, mark.to = points, points[0], points[len(points)-1]
	default:
		old := geometryBounds(mark)
		var next box
		if mark.tool == toolText {
			next = boxBetween(grips[(grip+2)%4], local)
		} else {
			next = gripResizeBox(old, grip, local)
		}
		minSide := float32(1)
		if mark.text().boxed {
			minSide = textBoxMinSide
		}
		if mark.tool == toolImage {
			minSide = boardImageMinSide
		}
		if next.W < minSide || next.H < minSide {
			return mark
		}
		mapPoint := func(point pt) pt {
			return pt{X: next.X + (point.X-old.X)*next.W/max(old.W, 1), Y: next.Y + (point.Y-old.Y)*next.H/max(old.H, 1)}
		}
		mapPoints := func(points strokePoints) strokePoints {
			out := slices.Clone(points)
			for index, point := range out {
				out[index] = mapPoint(point)
			}
			return out
		}
		if points := mark.points(); len(points) > 0 {
			mark.setPoints(mapPoints(points))
		} else if payload := mark.mosaic(); len(payload.points) > 0 {
			payload.points = mapPoints(payload.points)
			mark.data = payload
		}
		mark.from = pt{X: next.X, Y: next.Y}
		mark.to = pt{X: next.maxX(), Y: next.maxY()}
		if text := mark.text(); text.boxed {
			mark.data = text.laidOut(next)
		}
	}
	newCenter := mark.center()
	visible := rotated(newCenter, center, mark.rot)
	return mark.moved(visible.X-newCenter.X, visible.Y-newCenter.Y)
}

// reshapeImage drags a grip of a picture to at. With keepAspect a corner
// keeps the picture's proportions; otherwise an edge or corner stretches it.
func reshapeImage(mark annot, grip int, at pt, keepAspect bool) annot {
	center := mark.center()
	local := rotated(at, center, -mark.rot)
	if grip < 0 || grip >= len(shapeGrips(mark)) {
		return mark
	}
	old := boxBetween(mark.from, mark.to)
	next := reshapeBox(old, grip, local, keepAspect)
	if next.W < boardImageMinSide || next.H < boardImageMinSide {
		return mark
	}
	mark.from = pt{X: next.X, Y: next.Y}
	mark.to = pt{X: next.maxX(), Y: next.maxY()}
	newCenter := mark.center()
	visible := rotated(newCenter, center, mark.rot)
	return mark.moved(visible.X-newCenter.X, visible.Y-newCenter.Y)
}

func (o *overlay) paintEditGrips(p *ui.Painter) {
	index := o.annots.selected()
	if index < 0 {
		return
	}
	mark := o.annots.list[index]
	for _, point := range shapeGrips(mark) {
		at := o.toView(rotated(point, mark.center(), mark.rot))
		rect := ui.Rect{X: at.X - 4, Y: at.Y - 4, W: 8, H: 8}
		p.Fill(rect, ui.RGB(255, 255, 255), 2)
		p.Stroke(rect, accent, 2, 1)
	}
}

// pasteStep is how far each pasted copy of an annotation moves, so that a
// copy is not hidden under the one it came from.
const pasteStep = 12

// addMark appends a finished annotation and leaves it selected, so that it can
// be copied, pasted or deleted without picking it again.
func (s *session) addMark(mark annot) {
	s.annots.add(mark)
	s.annots.selectAt(len(s.annots.list) - 1)
}

// copyImageOrMark copies the selected annotation, leaving the capture open, or
// the whole picture, which closes it, as it does with nothing selected. A
// whiteboard is the exception: its selected picture goes to the system
// clipboard, and with nothing selected the whole board is copied without
// closing, since a board is a place to keep working in.
func (s *session) copyImageOrMark() {
	if index := s.annots.selected(); index >= 0 && s.mode == modeIdle {
		if s.whiteboard && s.annots.list[index].tool == toolImage {
			s.copyImageMark(index)
			return
		}
		s.copyMark()
		return
	}
	if s.whiteboard {
		s.copyBoardImage()
		return
	}
	s.copyAndClose()
}

// copyMark puts the selected annotation on the app's clipboard, relative to
// the selection, and reports whether it copied one.
func (s *session) copyMark() bool {
	index := s.annots.selected()
	if index < 0 || s.app == nil || !s.hasSel || s.mode != modeIdle {
		return false
	}
	mark := s.annots.list[index]
	if !mark.tool.copyable() {
		s.flash("「" + mark.tool.label() + "」标注随位置生成画面，暂不支持复制")
		return false
	}
	mark = mark.moved(-s.sel.X, -s.sel.Y)
	// A mosaic, blur or lens carries a picture of where it sat: the picture is
	// dropped here and baked from the new place when it is pasted.
	if payload := mark.mosaic(); payload.bitmap != nil || payload.pixels != nil {
		mark.data = mosaicMark{block: payload.block, points: payload.points}
	}
	s.app.copiedAnnot, s.app.pastedMarks = &mark, 0
	s.flash("已复制标注 · " + s.app.keys().keyHint("paste-mark") + " 粘贴")
	return true
}

// paste puts what the clipboard holds on the capture: a copied annotation
// first, and a picture from another app on a whiteboard, which reads the
// system clipboard when this app copied no annotation itself.
func (s *session) paste() bool {
	if s.whiteboard && s.project != nil && (s.app == nil || s.app.copiedAnnot == nil) {
		return s.pasteBoardImage()
	}
	return s.pasteMark()
}

// pasteMark adds a copy of the clipboard's annotation to the selection,
// stepping each copy further from the last one.
func (s *session) pasteMark() bool {
	if s.app == nil || s.app.copiedAnnot == nil {
		s.flash("先选中一个标注，按 " + s.app.keys().keyHint("copy") + " 复制后再粘贴")
		return false
	}
	if !s.hasSel || s.mode != modeIdle {
		return false
	}
	s.app.pastedMarks++
	step := float32(pasteStep) * float32(s.app.pastedMarks)
	mark := s.app.copiedAnnot.moved(s.sel.X+step, s.sel.Y+step)
	if mark.tool == toolNumber {
		// A badge counts its place in the picture, so a copy takes the next
		// number rather than the one it was copied with.
		mark.data = badgeNumber(s.annots.nextNumber())
	}
	if center := mark.center(); !s.sel.contains(center) {
		target := s.sel.center()
		mark = mark.moved(target.X-center.X, target.Y-center.Y)
	}
	place := func(result annot) {
		s.useTool(toolSelect)
		s.addMark(result)
	}
	switch mark.tool {
	case toolBlur:
		s.bakeBlurAsync(mark, place)
	case toolMosaic:
		finishMosaic(s, &mark)
		place(mark)
	default:
		place(mark)
	}
	return true
}
