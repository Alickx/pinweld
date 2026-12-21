package app

import (
	"image"

	"github.com/egoist/mygo/ui"
)

// startRotate begins turning the annotation at i around its center.
func (e *editor) startAnnotDrag(i int, sp pt, action mode) {
	e.annots.selectAt(i)
	e.moving = i
	e.drag.start = sp
	e.drag.annot = e.annots.list[i]
	e.drag.angle = angleTo(e.drag.annot.center(), sp)
	e.drag.changed = false
	e.drag.duplicate = false
	e.mode = action
}

func (e *editor) recordAnnotDrag() {
	if !e.drag.changed {
		if e.drag.duplicate {
			e.annots.add(e.drag.annot)
			e.moving = len(e.annots.list) - 1
			e.annots.selectAt(e.moving)
		} else {
			e.annots.begin()
		}
		e.drag.changed = true
	}
}

func (s *session) startStroke(sp pt) {
	mark := &annot{tool: s.tool, color: s.color, width: s.width, from: sp, to: sp, dashed: s.dashed}
	if start := mark.kind().start; start != nil {
		start(s, mark)
	}
	s.cur, s.guides, s.mode = mark, nil, modeDraw
	if mark.tool == toolPolyline {
		mark.data = strokePoints{sp}
		s.mode = modePolyline
		keys := s.app.keys()
		s.flash("单击加点 · 双击或 " + keys.keyHint("confirm") + " 结束折线 · " + keys.keyHint("cancel") + " 取消")
	}
}

// finishStroke commits the annotation being drawn.
func (s *session) finishStroke() {
	a := s.cur
	s.cur = nil
	if a == nil {
		return
	}
	if a.tool == toolRepair {
		s.mode = modeIdle
		s.assistImage(a)
		return
	}
	if finish := a.kind().finish; finish == nil || finish(s, a) {
		if a.tool == toolBlur {
			s.bakeBlurAsync(*a, s.addMark)
		} else {
			s.addMark(*a)
		}
	}
}

func (s *session) extendPolyline(at pt, finish bool) {
	mark := s.cur
	if mark == nil {
		return
	}
	points := mark.points()
	if s.sel.contains(at) && dist(points[len(points)-1], at) >= 2 {
		mark.data = append(points, at)
		mark.to = at
	}
	if finish {
		s.commitPolyline()
	}
}

func (s *session) commitPolyline() {
	if mark := s.cur; mark != nil && len(mark.points()) > 1 {
		mark.to = mark.points()[len(mark.points())-1]
		s.addMark(*mark)
	}
	s.cur = nil
	s.guides = nil
	s.mode = modeIdle
}

func startFreehand(_ *session, a *annot) { a.data = strokePoints{a.from} }
func startBadge(s *session, a *annot)    { a.data = badgeNumber(s.annots.nextNumber()) }

func startMosaic(s *session, a *annot) {
	mark := mosaicMark{block: s.block}
	if s.mosaic == mosaicBrush {
		mark.points = strokePoints{a.from}
	}
	a.data = mark
	if len(mark.points) > 0 {
		finishMosaic(s, a)
	}
}

func dragFreehand(_ *session, a *annot, sp pt) {
	points := a.points()
	if dist(points[len(points)-1], sp) >= 1.2 {
		a.data = append(points, sp)
	}
}

func dragExtent(_ *session, a *annot, sp pt) { a.to = sp }

func dragMosaic(s *session, a *annot, sp pt) {
	mark := a.mosaic()
	if len(mark.points) == 0 {
		a.to = sp
		return
	}
	if dist(mark.points[len(mark.points)-1], sp) >= 1.2 {
		mark.points = append(mark.points, sp)
		a.data = mark
		finishMosaic(s, a)
	}
}

func finishFreehand(_ *session, a *annot) bool {
	if points, ok := a.data.(strokePoints); ok && len(points) == 1 {
		a.data = append(points, pt{X: points[0].X + 0.5, Y: points[0].Y + 0.5})
	}
	a.cachePenInk()
	return true
}

func finishArea(_ *session, a *annot) bool {
	return abs(a.to.X-a.from.X) >= 3 && abs(a.to.Y-a.from.Y) >= 3
}

func finishArrow(s *session, a *annot) bool { return finishArea(s, a) || dist(a.from, a.to) >= 4 }

func finishRect(s *session, a *annot) bool {
	if !finishArea(s, a) {
		return false
	}
	a.data = cornerRadius(min(s.corner, min(abs(a.to.X-a.from.X), abs(a.to.Y-a.from.Y))/2))
	return true
}

func finishMosaic(s *session, a *annot) bool {
	mark := a.mosaic()
	mark = mark.withPixels(s.bakeMosaic(a, mark.block), true)
	a.data = mark
	return mark.bitmap != nil
}

// rebakeMosaic bakes the mosaic annotation at i again where it is now, after
// it was moved: it covers other pixels than the ones it began on.
func (s *session) rebakeMosaic(i int) {
	if i < 0 || i >= len(s.annots.list) {
		return
	}
	a := &s.annots.list[i]
	if a.tool != toolMosaic {
		return
	}
	finishMosaic(s, a)
}

func (s *session) rebakeEffect(index int) {
	if index < 0 || index >= len(s.annots.list) {
		return
	}
	mark := s.annots.list[index]
	if mark.tool == toolBlur {
		s.bakeBlurAsync(mark, func(result annot) { s.annots.list[index] = result })
	} else if mark.tool == toolLens {
		finishLens(s, &s.annots.list[index])
	} else {
		s.rebakeMosaic(index)
	}
}

// bakeMosaic renders the region of a mosaic annotation blocky, from the
// frozen pictures of the displays it covers.
func (s *session) bakeMosaic(a *annot, block int) *image.RGBA {
	r := a.mosaicArea()
	if r.W < 2 || r.H < 2 {
		return nil
	}
	scale := s.outputScale()
	if len(a.mosaic().points) > 0 {
		return s.compose(r, scale/float64(max(block, 2)))
	}
	img := s.compose(r, scale)
	if img == nil {
		return nil
	}
	return pixelatePixels(img, img.Bounds(), max(block, 1))
}

func finishLens(s *session, mark *annot) bool {
	if !finishArea(s, mark) {
		return false
	}
	area := boxBetween(mark.from, mark.to)
	focus := area.center()
	sample := box{X: focus.X - area.W/4, Y: focus.Y - area.H/4, W: area.W / 2, H: area.H / 2}
	mark.data = (mosaicMark{}).withPixels(s.compose(sample, s.outputScale()), true)
	return mark.mosaic().bitmap != nil
}

func paintLens(mark annot, painter *ui.Painter, originX, originY float32) {
	area := boxBetween(mark.from, mark.to).shifted(-originX, -originY)
	path := ellipsePath(area)
	if bitmap := mark.mosaic().bitmap; bitmap != nil {
		painter.ClipPath(path, func() { painter.ImageRegion(bitmap, ui.Rect{}, area.rect(), ui.ImageOptions{}) })
	}
	painter.StrokePath(path, mark.width, mark.color)
}

// rotationGripGap is how far above an annotation its turning grip sits.
const rotationGripGap = 22

// rotationGrip returns the middle of the grip that turns an annotation, in
// screen points, turned with the annotation it belongs to.
func rotationGrip(a annot) pt {
	b := a.localBounds()
	c := b.center()
	return rotated(pt{X: c.X, Y: b.Y - rotationGripGap}, c, a.rot)
}

// gripAt returns the annotation whose turning grip is under p, -1 for none.
func (e *editor) gripAt(p pt) int {
	if i := e.annots.selected(); i >= 0 {
		if dist(p, rotationGrip(e.annots.list[i])) <= 11 {
			return i
		}
		return -1
	}
	for i := len(e.annots.list) - 1; i >= 0; i-- {
		if dist(p, rotationGrip(e.annots.list[i])) <= 11 {
			return i
		}
	}
	return -1
}

// paintRotationGrip draws the grip that turns the annotation under the
// pointer, and the line that ties it to the annotation.
func (o *overlay) paintRotationGrip(p *ui.Painter) {
	sp := o.toScreen(o.ptr)
	i := o.annots.selected()
	if i < 0 && !o.ptrKnown {
		return
	}
	if i < 0 {
		i = o.annots.lastAt(sp)
	}
	if i < 0 {
		i = o.gripAt(sp)
	}
	if i < 0 {
		return
	}
	a := o.annots.list[i]
	b := a.localBounds()
	c := b.center()
	top := rotated(pt{X: c.X, Y: b.Y}, c, a.rot)
	grip := rotationGrip(a)
	from, to := o.toView(top), o.toView(grip)
	p.StrokePolyline([][2]float32{{from.X, from.Y}, {to.X, to.Y}}, 1, ui.RGBA(10, 132, 255, 0.9))
	r := ui.Rect{X: to.X - 9, Y: to.Y - 9, W: 18, H: 18}
	p.Fill(r, ui.RGBA(24, 24, 28, 0.95), 9)
	p.Stroke(r, accent, 9, 1)
	paintIconSized(p, insetRect(r, 4), iconRotate, ui.RGBA(255, 255, 255, 0.95), 11)
}

// resetSelection drops the selection and its annotations. The undo brings
// both back: the annotations went with the selection.
func (e *editor) resetSelection() {
	if len(e.annots.list) > 0 {
		e.annots.change(nil)
	}
	e.hasSel = false
	e.sel = box{}
	e.cur = nil
	e.mode = modeIdle
	e.useTool(toolSelect)
	e.guides = nil
}
