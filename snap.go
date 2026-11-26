package main

import "github.com/egoist/mygo/ui"

// snapReach is how close, in points, something must come to a line before
// it snaps to it.
const snapReach float32 = 6

// guide is an alignment line the pointer snapped to, in screen points: a
// vertical line at x, or a horizontal one at y, drawn from one end of what
// it aligns to the other.
type guide struct {
	vertical bool
	at       float32
	from, to float32
}

// axisValues returns the positions of b along an axis: its two edges and
// its center.
func axisValues(b box, vertical bool) [3]float32 {
	if vertical {
		return [3]float32{b.X, b.center().X, b.maxX()}
	}
	return [3]float32{b.Y, b.center().Y, b.maxY()}
}

// axisSpan returns the extent of b across the axis, along it.
func axisSpan(b box, vertical bool) (from, to float32) {
	if vertical {
		return b.Y, b.maxY()
	}
	return b.X, b.maxX()
}

// snapAxis returns the smallest move that lines one of mine up with one of
// the positions of the targets, within reach, and the guide of that line.
func snapAxis(mine []float32, targets []box, vertical bool, reach float32) (float32, []guide) {
	best, at, found := float32(0), float32(0), false
	for _, m := range mine {
		for _, t := range targets {
			for _, v := range axisValues(t, vertical) {
				d := v - m
				if abs(d) <= reach && (!found || abs(d) < abs(best)) {
					best, at, found = d, v, true
				}
			}
		}
	}
	if !found {
		return 0, nil
	}
	// The line runs across every target it touches, so that it shows what
	// it holds the two things to.
	from, to := float32(0), float32(0)
	for _, t := range targets {
		for _, v := range axisValues(t, vertical) {
			if abs(v-at) > 0.5 {
				continue
			}
			f, e := axisSpan(t, vertical)
			if from == 0 && to == 0 {
				from, to = f, e
				continue
			}
			from, to = min(from, f), max(to, e)
		}
	}
	return best, []guide{{vertical: vertical, at: at, from: from, to: to}}
}

// snapBox moves b by the smallest step per axis that lines one of its
// edges or its center up with a target, within reach.
func snapBox(b box, targets []box, reach float32) (box, []guide) {
	dx, gx := snapAxis([]float32{b.X, b.center().X, b.maxX()}, targets, true, reach)
	dy, gy := snapAxis([]float32{b.Y, b.center().Y, b.maxY()}, targets, false, reach)
	b.X += dx
	b.Y += dy
	return b, append(gx, gy...)
}

// snapPoint moves p to the nearest target line per axis, within reach.
func snapPoint(p pt, targets []box, reach float32) (pt, []guide) {
	dx, gx := snapAxis([]float32{p.X}, targets, true, reach)
	dy, gy := snapAxis([]float32{p.Y}, targets, false, reach)
	return pt{X: p.X + dx, Y: p.Y + dy}, append(gx, gy...)
}

// paintGuides draws the lines a drag snapped to, with the painter of a
// view whose origin is (ox, oy) in screen points.
func paintGuides(p *ui.Painter, guides []guide, ox, oy float32) {
	if len(guides) == 0 {
		return
	}
	color := ui.RGBA(255, 64, 168, 0.9)
	for _, g := range guides {
		if g.vertical {
			p.Fill(ui.Rect{X: g.at - ox - 0.5, Y: g.from - oy, W: 1, H: g.to - g.from}, color, 0)
			continue
		}
		p.Fill(ui.Rect{X: g.from - ox, Y: g.at - oy - 0.5, W: g.to - g.from, H: 1}, color, 0)
	}
}
