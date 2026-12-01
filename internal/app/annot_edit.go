package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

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
		fallthrough
	case toolRect, toolEllipse, toolBlur, toolMosaic, toolPen, toolMarker, toolSticker:
		corners := geometryBounds(mark).corners()
		return corners[:]
	default:
		return nil
	}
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
		fixed := grips[(grip+2)%4]
		next := boxBetween(fixed, local)
		minSide := float32(1)
		if mark.text().boxed {
			minSide = textBoxMinSide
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
			mark.data = mapPoints(points)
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
// the whole picture, which closes it, as it does with nothing selected.
func (s *session) copyImageOrMark() {
	if s.annots.selected() >= 0 && s.mode == modeIdle {
		s.copyMark()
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
