package main

import (
	"image"
	"math"

	"github.com/egoist/mygo/ui"
)

// pt is a point in points: on screen, in the display's coordinates, or in a
// window's, depending on what the code around it holds.
type pt struct{ X, Y float32 }

// box is an axis-aligned rectangle in points.
type box struct{ X, Y, W, H float32 }

func (b box) rect() ui.Rect { return ui.Rect{X: b.X, Y: b.Y, W: b.W, H: b.H} }

func (b box) empty() bool { return b.W <= 0 || b.H <= 0 }

func (b box) maxX() float32 { return b.X + b.W }
func (b box) maxY() float32 { return b.Y + b.H }

func (b box) center() pt { return pt{X: b.X + b.W/2, Y: b.Y + b.H/2} }

func (b box) contains(p pt) bool {
	return p.X >= b.X && p.X <= b.maxX() && p.Y >= b.Y && p.Y <= b.maxY()
}

// inset shrinks b by d on every side, never past nothing.
func (b box) inset(d float32) box {
	n := box{X: b.X + d, Y: b.Y + d, W: b.W - 2*d, H: b.H - 2*d}
	if n.W < 0 {
		n.W = 0
	}
	if n.H < 0 {
		n.H = 0
	}
	return n
}

// union returns the smallest box holding both.
func (b box) union(o box) box {
	if b.empty() {
		return o
	}
	if o.empty() {
		return b
	}
	x, y := min(b.X, o.X), min(b.Y, o.Y)
	return box{X: x, Y: y, W: max(b.maxX(), o.maxX()) - x, H: max(b.maxY(), o.maxY()) - y}
}

// clamp keeps b inside area, moving it and then shrinking it.
func (b box) clamp(area box) box {
	if b.W > area.W {
		b.W = area.W
	}
	if b.H > area.H {
		b.H = area.H
	}
	b.X = min(max(b.X, area.X), area.maxX()-b.W)
	b.Y = min(max(b.Y, area.Y), area.maxY()-b.H)
	return b
}

// pixels returns the box as whole pixels of a display of the given scale,
// relative to origin, for cropping a capture.
func (b box) pixels(scale float64, origin image.Point) image.Rectangle {
	x0 := int(math.Round(float64(b.X) * scale))
	y0 := int(math.Round(float64(b.Y) * scale))
	x1 := int(math.Round(float64(b.maxX()) * scale))
	y1 := int(math.Round(float64(b.maxY()) * scale))
	return image.Rect(x0+origin.X, y0+origin.Y, x1+origin.X, y1+origin.Y)
}

// boxBetween returns the box between two corners, in any order.
func boxBetween(a, b pt) box {
	return box{X: min(a.X, b.X), Y: min(a.Y, b.Y), W: float32(math.Abs(float64(b.X - a.X))), H: float32(math.Abs(float64(b.Y - a.Y)))}
}

// distToSegment returns how far p is from the segment a–b.
func distToSegment(p, a, b pt) float32 {
	dx, dy := b.X-a.X, b.Y-a.Y
	if dx == 0 && dy == 0 {
		return float32(math.Hypot(float64(p.X-a.X), float64(p.Y-a.Y)))
	}
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / (dx*dx + dy*dy)
	t = min(max(t, 0), 1)
	x, y := a.X+t*dx, a.Y+t*dy
	return float32(math.Hypot(float64(p.X-x), float64(p.Y-y)))
}

// ellipsePath returns the outline of an ellipse in the given box.
func ellipsePath(r box) *ui.Path {
	// The cubic arcs of a quarter circle, as every renderer draws them.
	const k = 0.5522847498
	cx, cy := r.center().X, r.center().Y
	rx, ry := r.W/2, r.H/2
	ox, oy := rx*k, ry*k
	p := &ui.Path{}
	p.MoveTo(cx, cy-ry)
	p.CubeTo(cx+ox, cy-ry, cx+rx, cy-oy, cx+rx, cy)
	p.CubeTo(cx+rx, cy+oy, cx+ox, cy+ry, cx, cy+ry)
	p.CubeTo(cx-ox, cy+ry, cx-rx, cy+oy, cx-rx, cy)
	p.CubeTo(cx-rx, cy-oy, cx-ox, cy-ry, cx, cy-ry)
	return p.Close()
}

// arrowHead returns the two corners of the head of an arrow that points
// from a to b, and the point of its shaft where the head begins.
func arrowHead(a, b pt, size float32) (left, right, base pt) {
	ang := math.Atan2(float64(b.Y-a.Y), float64(b.X-a.X))
	spread := 0.5 // radians either side of the shaft
	left = pt{
		X: b.X - float32(math.Cos(ang-spread))*size,
		Y: b.Y - float32(math.Sin(ang-spread))*size,
	}
	right = pt{
		X: b.X - float32(math.Cos(ang+spread))*size,
		Y: b.Y - float32(math.Sin(ang+spread))*size,
	}
	base = pt{
		X: b.X - float32(math.Cos(ang))*size*0.85,
		Y: b.Y - float32(math.Sin(ang))*size*0.85,
	}
	return
}

// intersected returns the part of b inside o, empty when they do not meet.
func (b box) intersected(o box) box {
	x0, y0 := max(b.X, o.X), max(b.Y, o.Y)
	x1, y1 := min(b.maxX(), o.maxX()), min(b.maxY(), o.maxY())
	if x1 <= x0 || y1 <= y0 {
		return box{}
	}
	return box{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// covers reports whether b and o share any area.
func (b box) covers(o box) bool { return !b.intersected(o).empty() }

// grow returns b grown by d on every side, the opposite of inset.
func (b box) grow(d float32) box { return b.inset(-d) }

// shifted returns b moved by (dx, dy).
func (b box) shifted(dx, dy float32) box {
	return box{X: b.X + dx, Y: b.Y + dy, W: b.W, H: b.H}
}

// corners returns the corners of b, clockwise from its top left.
func (b box) corners() [4]pt {
	return [4]pt{
		{X: b.X, Y: b.Y},
		{X: b.maxX(), Y: b.Y},
		{X: b.maxX(), Y: b.maxY()},
		{X: b.X, Y: b.maxY()},
	}
}

// rotated turns p by degrees around c, clockwise on a screen whose y grows
// down, as ui.Rotation turns a picture.
func rotated(p, c pt, degrees float32) pt {
	if degrees == 0 {
		return p
	}
	rad := float64(degrees) * math.Pi / 180
	sin, cos := math.Sin(rad), math.Cos(rad)
	dx, dy := float64(p.X-c.X), float64(p.Y-c.Y)
	return pt{X: c.X + float32(dx*cos-dy*sin), Y: c.Y + float32(dx*sin+dy*cos)}
}

// rotatedBox returns the box that holds b turned by degrees around c.
func rotatedBox(b box, c pt, degrees float32) box {
	if degrees == 0 {
		return b
	}
	corners := b.corners()
	for i, p := range corners {
		corners[i] = rotated(p, c, degrees)
	}
	return pointsBox(corners[:])
}

// pointsBox returns the smallest box that holds every point, which a box of
// a stroke or of a turned shape is made of.
func pointsBox(points []pt) box {
	if len(points) == 0 {
		return box{}
	}
	minX, maxX := points[0].X, points[0].X
	minY, maxY := points[0].Y, points[0].Y
	for _, p := range points[1:] {
		minX, maxX = min(minX, p.X), max(maxX, p.X)
		minY, maxY = min(minY, p.Y), max(maxY, p.Y)
	}
	return box{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

// angleTo returns the direction from c to p, in degrees, 0 pointing right.
func angleTo(c, p pt) float32 {
	return float32(math.Atan2(float64(p.Y-c.Y), float64(p.X-c.X)) * 180 / math.Pi)
}

// normalizeAngle returns an angle in (-180, 180].
func normalizeAngle(deg float32) float32 {
	for deg > 180 {
		deg -= 360
	}
	for deg <= -180 {
		deg += 360
	}
	return deg
}

// textWidth estimates how wide a line of text is, in points: a Latin letter
// takes about 0.6 of the size, a Han character or an emoji a whole one.
func textWidth(s string, size float32) float32 {
	w := float32(0)
	for _, r := range s {
		if isWideRune(r) {
			w += size
			continue
		}
		w += size * 0.6
	}
	return w
}

// isWideRune reports whether a character is drawn a whole em wide, as the
// CJK scripts and the emoji are.
func isWideRune(r rune) bool {
	switch {
	case r < 0x1100:
		return false
	case r <= 0x115f, r >= 0x2e80 && r <= 0xa4cf, r >= 0xac00 && r <= 0xd7a3,
		r >= 0xf900 && r <= 0xfaff, r >= 0xfe30 && r <= 0xfe4f,
		r >= 0xff00 && r <= 0xff60, r >= 0xffe0 && r <= 0xffe6,
		r >= 0x1f300 && r <= 0x1faff, r >= 0x20000 && r <= 0x3fffd:
		return true
	}
	return false
}

// distanceToBox returns how far p is outside b, 0 inside it.
func distanceToBox(p pt, b box) float32 {
	dx := max(b.X-p.X, 0, p.X-b.maxX())
	dy := max(b.Y-p.Y, 0, p.Y-b.maxY())
	return float32(math.Hypot(float64(dx), float64(dy)))
}
