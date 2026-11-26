package main

import "github.com/egoist/mygo/ui"

// startRotate begins turning the annotation at i around its center.
func (o *overlay) startRotate(i int, sp pt) {
	if i < 0 || i >= len(o.annots.list) {
		return
	}
	o.annots.begin()
	o.moving = i
	o.drag.annot = o.annots.list[i]
	o.drag.angle = angleTo(o.drag.annot.center(), sp)
	o.mode = modeRotateAnnot
}

// finishStroke commits the annotation being drawn.
func (o *overlay) finishStroke() {
	a := o.cur
	o.cur = nil
	if a == nil {
		return
	}
	switch a.tool {
	case toolPen, toolMarker:
		if len(a.pts) < 2 {
			// A dot: a short stroke, so that it shows.
			a.pts = append(a.pts, pt{X: a.pts[0].X + 0.5, Y: a.pts[0].Y + 0.5})
		}
	case toolNumber:
		// A click is enough for a badge.
	case toolMosaic:
		if a.mosaic = o.bakeMosaic(a); a.mosaic == nil {
			return
		}
	case toolRect:
		if abs(a.to.X-a.from.X) < 3 || abs(a.to.Y-a.from.Y) < 3 {
			return
		}
		if o.corner > 0 {
			a.radius = min(o.corner, min(abs(a.to.X-a.from.X), abs(a.to.Y-a.from.Y))/2)
		}
	default:
		if abs(a.to.X-a.from.X) < 3 || abs(a.to.Y-a.from.Y) < 3 {
			if a.tool == toolEllipse {
				return
			}
			if dist(a.from, a.to) < 4 {
				return
			}
		}
	}
	o.annots.add(*a)
}

// rebakeMosaic bakes the mosaic annotation at i again where it is now, after
// it was moved: it covers other pixels than the ones it began on.
func (o *overlay) rebakeMosaic(i int) {
	if i < 0 || i >= len(o.annots.list) {
		return
	}
	a := &o.annots.list[i]
	if a.tool != toolMosaic {
		return
	}
	if b := o.bakeMosaic(a); b != nil {
		a.mosaic = b
	}
}

// bakeMosaic renders the region of a mosaic annotation blocky, from the
// frozen pictures of the displays it covers.
func (o *overlay) bakeMosaic(a *annot) *ui.Bitmap {
	r := boxBetween(a.from, a.to)
	if r.W < 2 || r.H < 2 {
		return nil
	}
	scale := o.shot.Display.Scale
	if scale <= 0 {
		scale = 1
	}
	img := o.sess.compose(r, scale)
	if img == nil {
		return nil
	}
	return pixelate(img, img.Bounds(), o.block)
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
func (o *overlay) gripAt(p pt) int {
	for i := len(o.annots.list) - 1; i >= 0; i-- {
		if dist(p, rotationGrip(o.annots.list[i])) <= 11 {
			return i
		}
	}
	return -1
}

// paintRotationGrip draws the grip that turns the annotation under the
// pointer, and the line that ties it to the annotation.
func (o *overlay) paintRotationGrip(p *ui.Painter, origin pt) {
	sp := o.toScreen(o.ptr)
	i := o.annots.lastAt(sp)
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
func (o *overlay) resetSelection() {
	if len(o.annots.list) > 0 {
		o.annots.change(nil)
	}
	o.hasSel = false
	o.sel = box{}
	o.cur = nil
	o.mode = modeIdle
	o.tool = toolSelect
	o.guides = nil
	o.hoverCtrl, o.ctrlLabel = box{}, ""
}
