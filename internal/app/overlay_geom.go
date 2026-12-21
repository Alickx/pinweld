package app

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// dragTargets are what the selection lines up with while it moves: the
// displays it can cover, and the annotations on it.
func (s *session) dragTargets() []box {
	out := make([]box, 0, len(s.overlays)+len(s.annots.list))
	for _, ov := range s.overlays {
		if ov.shot != nil {
			out = append(out, ov.viewArea())
		}
	}
	for _, a := range s.annots.list {
		out = append(out, a.bounds())
	}
	return out
}

// annotTargets are what an annotation lines up with: the selection, and the
// other annotations. except is the one being dragged, -1 for none.
func (e *editor) annotTargets(except int) []box {
	out := make([]box, 0, len(e.annots.list)+1)
	out = append(out, e.sel)
	for i, a := range e.annots.list {
		if i == except {
			continue
		}
		out = append(out, a.bounds())
	}
	return out
}

// snappedBox snaps b when snapping is on.
func snappedBox(b box, targets []box, on bool) (box, []guide) {
	if !on {
		return b, nil
	}
	return snapBox(b, targets, snapReach)
}

// snappedAnnot snaps an annotation through its box when snapping is on.
func snappedAnnot(a annot, targets []box, on bool) (annot, []guide) {
	if !on || a.rot != 0 {
		return a, nil
	}
	b := a.localBounds()
	next, guides := snapBox(b, targets, snapReach)
	dx, dy := next.X-b.X, next.Y-b.Y
	if dx == 0 && dy == 0 {
		return a, nil
	}
	return a.moved(dx, dy), guides
}

// draggedRegion returns the region a drag from start to end draws: a plain
// box, a square with Shift, and one from the start point outward with Alt.
func draggedRegion(start, end pt, mods ui.Modifiers) box {
	if mods&ui.Alt != 0 {
		d := pt{X: end.X - start.X, Y: end.Y - start.Y}
		start = pt{X: start.X - d.X, Y: start.Y - d.Y}
	}
	b := boxBetween(start, end)
	if mods&ui.Shift != 0 {
		// The longer side wins, so that the region grows under the pointer.
		side := max(b.W, b.H)
		if end.X < start.X {
			b.X = start.X - side
		}
		if end.Y < start.Y {
			b.Y = start.Y - side
		}
		b.W, b.H = side, side
	}
	return b
}

// keepAspect returns the selection a grip drag of orig by handle makes, at
// the shape of orig: the corner opposite the grip stays where it is.
func keepAspect(orig, next box, h handle) box {
	if orig.W < 1 || orig.H < 1 {
		return next
	}
	ratio := orig.W / orig.H
	switch h {
	case handleNW:
		next.H = next.W / ratio
		next.Y = orig.maxY() - next.H
	case handleNE:
		next.H = next.W / ratio
		next.Y = orig.maxY() - next.H
	case handleSW:
		next.H = next.W / ratio
	case handleSE:
		next.H = next.W / ratio
	case handleE:
		next.H = next.W / ratio
	case handleW:
		next.H = next.W / ratio
		next.X = orig.maxX() - next.W
		next.Y = orig.maxY() - next.H
	case handleS:
		next.W = next.H * ratio
	case handleN:
		next.W = next.H * ratio
		next.Y = orig.maxY() - next.H
	}
	return next
}

// dist returns how far apart two points are.
func dist(a, b pt) float32 {
	return float32(math.Hypot(float64(b.X-a.X), float64(b.Y-a.Y)))
}

func (s *session) resizeHandleAt(point pt) handle {
	if s.project != nil || s.region.fixed() || s.tool == toolPolyline {
		return handleNone
	}
	return selectionHandle(s.sel, point)
}

// selectionHandle returns the grip of the selection a pointer at p holds.
func selectionHandle(sel box, p pt) handle {
	const reach = 7
	near := func(v, edge float32) bool { return abs(v-edge) <= reach }
	if !sel.inset(-reach).contains(p) {
		return handleNone
	}
	left, right := near(p.X, sel.X), near(p.X, sel.maxX())
	top, bottom := near(p.Y, sel.Y), near(p.Y, sel.maxY())
	switch {
	case left && top:
		return handleNW
	case right && top:
		return handleNE
	case left && bottom:
		return handleSW
	case right && bottom:
		return handleSE
	case top:
		return handleN
	case bottom:
		return handleS
	case left:
		return handleW
	case right:
		return handleE
	}
	return handleNone
}

// resizeSelection drags the grip h of the selection sel to p, and returns
// the selection that leaves, flipped rather than inside out.
func resizeSelection(sel box, h handle, p pt) box {
	b := sel
	switch h {
	case handleN:
		b.H = b.maxY() - p.Y
		b.Y = p.Y
	case handleS:
		b.H = p.Y - b.Y
	case handleW:
		b.W = b.maxX() - p.X
		b.X = p.X
	case handleE:
		b.W = p.X - b.X
	case handleNW:
		b.H = b.maxY() - p.Y
		b.Y = p.Y
		b.W = b.maxX() - p.X
		b.X = p.X
	case handleNE:
		b.H = b.maxY() - p.Y
		b.Y = p.Y
		b.W = p.X - b.X
	case handleSW:
		b.H = p.Y - b.Y
		b.W = b.maxX() - p.X
		b.X = p.X
	case handleSE:
		b.H = p.Y - b.Y
		b.W = p.X - b.X
	}
	if b.W < 0 {
		b.X, b.W = b.maxX(), -b.W
	}
	if b.H < 0 {
		b.Y, b.H = b.maxY(), -b.H
	}
	return b
}
