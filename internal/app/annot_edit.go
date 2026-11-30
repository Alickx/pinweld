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

func (s *session) copyMark() {
	if index := s.annots.selected(); index >= 0 && s.app != nil && s.mode == modeIdle {
		mark := s.annots.list[index].moved(-s.sel.X, -s.sel.Y)
		payload := mark.mosaic()
		if payload.bitmap != nil {
			payload.bitmap = nil
			mark.data = payload
		}
		s.app.copiedAnnot = &mark
		s.flash("已复制标注 · " + s.app.keys().keyHint("paste-mark") + " 粘贴")
	}
}

func (s *session) pasteMark() {
	if s.app == nil || s.app.copiedAnnot == nil || !s.hasSel || s.mode != modeIdle {
		return
	}
	mark := s.app.copiedAnnot.moved(s.sel.X+12, s.sel.Y+12)
	if center := mark.center(); !s.sel.contains(center) {
		target := s.sel.center()
		mark = mark.moved(target.X-center.X, target.Y-center.Y)
	}
	add := func(result annot) {
		s.annots.add(result)
		s.useTool(toolSelect)
		s.annots.selectAt(len(s.annots.list) - 1)
	}
	switch mark.tool {
	case toolBlur:
		s.bakeBlurAsync(mark, add)
	case toolMosaic:
		finishMosaic(s, &mark)
		add(mark)
	default:
		add(mark)
	}
}
