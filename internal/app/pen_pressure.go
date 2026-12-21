package app

import (
	"math"
	"runtime"

	"github.com/egoist/mygo/ui"
)

type penStroke struct {
	points   strokePoints
	pressure []float32 // one normalized pressure sample per point
	ink      *ui.Path
	inkWidth float32
	inkDash  bool
}

type tabletSample struct {
	at       pt
	pressure float32
}

type tabletEraseGesture struct {
	last      pt
	before    annotState
	removed   []bool
	temporary bool
}

func pressureBrush(kind tool) bool { return kind == toolPen || kind == toolMarker }

func windowsPressureBrush(kind tool) bool {
	return runtime.GOOS == "windows" && pressureBrush(kind)
}

func (s *session) drawingPressureStroke() bool {
	if s.mode != modeDraw || s.cur == nil {
		return false
	}
	_, ok := s.cur.data.(penStroke)
	return ok
}

// beginTabletContact handles ink and eraser contacts on the editable canvas.
// Other tools keep the normal pointer routing, including selection drags.
func (o *overlay) beginTabletContact(at pt, pressure float32, erase bool) bool {
	s := o.sess
	if !erase && s.tool != toolEraser && !pressureBrush(s.tool) {
		return false
	}
	if s.mode != modeIdle || s.tabletInk != nil || !s.hasSel || s.blurBusy || s.replay != nil ||
		s.dimensions != nil || s.numEdit != nil || s.numDrag != nil || s.textResize != nil ||
		o.text != nil || o.boardStyleOpen || s.moreOpen || s.pickColor || o.tb.panel.contains(at) {
		return false
	}
	sp := o.toScreen(at)
	if !o.area().contains(at) || !s.sel.contains(sp) || s.resizeHandleAt(sp) != handleNone {
		return false
	}

	s.flushPendingNumericScroll()
	s.activate(o)
	s.pointing(o)
	o.ptr, o.ptrKnown, o.precise, o.mods = at, true, false, 0
	if erase || s.tool == toolEraser {
		o.tabletErase = &tabletEraseGesture{last: sp, before: s.annots.state(), temporary: erase}
		o.eraseTabletInkAt(sp)
	} else {
		s.cur = &annot{tool: s.tool, color: s.color, width: s.width, from: sp, to: sp, dashed: s.dashed,
			data: penStroke{points: strokePoints{sp}, pressure: []float32{pressureSample(pressure, 0.5)}}}
	}
	s.guides, s.mode, s.tabletInk = nil, modeDraw, o
	s.refresh(o) // Windows requests the initial frame on the contact's window.
	return true
}

// trackTabletBrushHover updates the cached position without rebuilding the
// canvas when the cursor and everything under it stay visually unchanged.
func (o *overlay) trackTabletBrushHover(at pt) bool {
	s := o.sess
	if !pressureBrush(s.tool) || s.tabletInk != nil || s.mode != modeIdle || s.active != o ||
		!o.hasSel || !o.ptrKnown || o.precise || o.text != nil || o.boardStyleOpen ||
		s.moreOpen || s.numEdit != nil || s.dimensions != nil || s.blurBusy || s.replay != nil || s.pickColor {
		return false
	}
	for _, p := range []pt{o.ptr, at} {
		if !o.area().contains(p) || o.tb.panel.contains(p) {
			return false
		}
		sp := o.toScreen(p)
		if !o.sel.contains(sp) || s.resizeHandleAt(sp) != handleNone {
			return false
		}
	}
	o.ptr = at
	return true
}

func (o *overlay) moveTabletInk(samples []tabletSample) {
	s := o.sess
	if len(samples) == 0 || s.tabletInk != o {
		return
	}
	if erase := o.tabletErase; erase != nil {
		for _, sample := range samples {
			next := o.toScreen(sample.at)
			steps := max(1, int(math.Ceil(float64(dist(erase.last, next))/4)))
			for i := 1; i <= steps; i++ {
				f := float32(i) / float32(steps)
				o.eraseTabletInkAt(pt{X: erase.last.X + (next.X-erase.last.X)*f, Y: erase.last.Y + (next.Y-erase.last.Y)*f})
			}
			erase.last = next
		}
	} else if s.drawingPressureStroke() {
		pen := s.cur.data.(penStroke)
		for _, sample := range samples {
			pen = pen.dragged(o.toScreen(sample.at), sample.pressure)
		}
		s.cur.data = pen
	}
	o.ptr, o.ptrKnown = samples[len(samples)-1].at, true
	s.refresh(nil)
}

func (o *overlay) eraseTabletInkAt(at pt) {
	erase := o.tabletErase
	marks := erase.before.list
	hit := lastAnnotAt(marks, at)
	if hit < 0 || erase.temporary && !tabletErasable(marks[hit].tool) {
		return
	}
	if erase.removed == nil {
		erase.removed = make([]bool, len(marks))
		o.annots.selectAt(-1)
	}
	if erase.removed[hit] {
		return
	}
	erase.removed[hit] = true
	remaining := o.annots.list[:0]
	for index, mark := range marks {
		if !erase.removed[index] {
			remaining = append(remaining, mark)
		}
	}
	clear(o.annots.list[len(remaining):])
	o.annots.list = remaining
}

func tabletErasable(kind tool) bool {
	switch kind {
	case toolPen, toolMarker, toolRect, toolEllipse, toolArrow, toolLine, toolPolyline, toolNumber, toolSticker:
		return true
	default:
		return false
	}
}

func (o *overlay) endTabletInk(commit bool) {
	s := o.sess
	if s.tabletInk != o {
		return
	}
	s.tabletInk = nil
	if erase := o.tabletErase; erase != nil {
		if erase.removed != nil {
			remaining := s.annots.list
			s.annots.restore(erase.before)
			if commit {
				s.annots.change(remaining)
			}
		}
		o.tabletErase = nil
	} else if s.drawingPressureStroke() {
		if commit {
			s.finishStroke()
		} else {
			s.cur = nil
		}
	}
	s.mode, s.guides = modeIdle, nil
	s.refresh(nil)
}

func (a *annot) cachePenInk() {
	if pen, ok := a.data.(penStroke); ok {
		width := a.width
		if a.tool == toolMarker {
			width *= 4
		}
		pen.ink = pen.outline(width, a.dashed)
		pen.inkWidth, pen.inkDash = width, a.dashed
		a.data = pen
	}
}

func (mark penStroke) outline(width float32, dashed bool) *ui.Path {
	if mark.ink != nil && mark.inkWidth == width && mark.inkDash == dashed {
		return mark.ink
	}
	path := &ui.Path{}
	points := points2(mark.points, 0, 0)
	if dashed && len(points) > 1 {
		paintDashedStroke(width, points, mark.pressure, func(points [][2]float32, pressure []float32) {
			addPressureStroke(path, points, pressure, width)
		})
	} else {
		addPressureStroke(path, points, mark.pressure, width)
	}
	return path
}

func pressureSample(value, fallback float32) float32 {
	if !(value > 0) {
		return fallback
	}
	return min(value, 1)
}

func (mark penStroke) dragged(at pt, pressure float32) penStroke {
	last := len(mark.points) - 1
	value := pressureSample(pressure, mark.pressure[last])
	if at == mark.points[last] {
		mark.pressure[last] = value
	} else if dist(mark.points[last], at) >= 1.2 {
		mark.points = append(mark.points, at)
		mark.pressure = append(mark.pressure, value)
	}
	return mark
}

func addPressureStroke(path *ui.Path, points [][2]float32, pressure []float32, width float32) {
	// Keep a visible line at light pressure and reach the selected width at full pressure.
	radius := func(sample float32) float32 { return width / 2 * (0.25 + 0.75*sample) }
	for i, point := range points {
		x, y := point[0], point[1]
		r := radius(pressure[i])
		path.Circle(x, y, r)
		if i == 0 {
			continue
		}
		px, py := points[i-1][0], points[i-1][1]
		length := dist(pt{X: px, Y: py}, pt{X: x, Y: y})
		if length > 0 {
			nx, ny := (py-y)/length, (x-px)/length
			pr := radius(pressure[i-1])
			path.MoveTo(px-nx*pr, py-ny*pr).LineTo(x-nx*r, y-ny*r).
				LineTo(x+nx*r, y+ny*r).LineTo(px+nx*pr, py+ny*pr).Close()
		}
	}
}
