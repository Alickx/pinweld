package screen

import "image"

// dipMonitor is a display described in physical screen pixels together with its
// effective DPI. On Windows, monitors can have distinct DPI values; this layout
// mirrors mygo's internal/windows dipSpace so screen capture bounds, overlay
// window placement, cursor coordinates, and enumerated window rectangles all
// share the exact same DIP coordinate space.
type dipMonitor struct {
	id      uint32
	bounds  image.Rectangle // physical pixels
	dpi     int
	primary bool
}

type dipSpace struct {
	monitors []dipMonitor
	minDPI   int
}

func newDIPSpace(monitors []dipMonitor, fallbackDPI int) dipSpace {
	if fallbackDPI <= 0 {
		fallbackDPI = 96
	}
	s := dipSpace{minDPI: fallbackDPI, monitors: make([]dipMonitor, len(monitors))}
	for i, m := range monitors {
		if m.dpi <= 0 {
			m.dpi = fallbackDPI
		}
		s.monitors[i] = m
		if i == 0 || m.dpi < s.minDPI {
			s.minDPI = m.dpi
		}
	}
	return s
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

func scaledInt(v, num, den int) int {
	return floorDiv(2*v*num+den, 2*den)
}

func (s dipSpace) origin(i int) (px image.Point, dip image.Point, dpi int) {
	if i < 0 || i >= len(s.monitors) {
		return image.Point{}, image.Point{}, s.minDPI
	}
	m := s.monitors[i]
	px = m.bounds.Min
	dip = image.Pt(scaledInt(px.X, 96, s.minDPI), scaledInt(px.Y, 96, s.minDPI))
	return px, dip, m.dpi
}

func (s dipSpace) toDIPOn(i int, r image.Rectangle) image.Rectangle {
	px, dip, dpi := s.origin(i)
	x := dip.X + scaledInt(r.Min.X-px.X, 96, dpi)
	y := dip.Y + scaledInt(r.Min.Y-px.Y, 96, dpi)
	w := scaledInt(r.Dx(), 96, dpi)
	h := scaledInt(r.Dy(), 96, dpi)
	return image.Rect(x, y, x+w, y+h)
}

func (s dipSpace) displayDIP(i int) image.Rectangle {
	return s.toDIPOn(i, s.monitors[i].bounds)
}

func (s dipSpace) pixelMonitor(r image.Rectangle) int {
	return mostOverlapping(r, len(s.monitors), func(i int) image.Rectangle { return s.monitors[i].bounds })
}

func (s dipSpace) dipMonitor(r image.Rectangle) int {
	return mostOverlapping(r, len(s.monitors), func(i int) image.Rectangle { return s.displayDIP(i) })
}

func (s dipSpace) rectToDIP(r image.Rectangle) image.Rectangle {
	return s.toDIPOn(s.pixelMonitor(r), r)
}

func (s dipSpace) pointToPixels(x, y int) image.Point {
	i := s.dipMonitor(image.Rect(x, y, x+1, y+1))
	px, dip, dpi := s.origin(i)
	return image.Pt(px.X-floorDiv(-(x-dip.X)*dpi, 96), px.Y-floorDiv(-(y-dip.Y)*dpi, 96))
}

func mostOverlapping(r image.Rectangle, n int, bounds func(int) image.Rectangle) int {
	if n == 0 {
		return -1
	}
	if r.Dx() < 1 {
		r.Max.X = r.Min.X + 1
	}
	if r.Dy() < 1 {
		r.Max.Y = r.Min.Y + 1
	}
	best := 0
	var bestArea, bestDist int64
	for i := range n {
		b := bounds(i)
		w := min(r.Max.X, b.Max.X) - max(r.Min.X, b.Min.X)
		h := min(r.Max.Y, b.Max.Y) - max(r.Min.Y, b.Min.Y)
		var area, dist int64
		if w > 0 && h > 0 {
			area = int64(w) * int64(h)
		} else {
			dx, dy := int64(max(0, -w)), int64(max(0, -h))
			dist = dx*dx + dy*dy
		}
		if i == 0 || area > bestArea || (area == bestArea && dist < bestDist) {
			best, bestArea, bestDist = i, area, dist
		}
	}
	return best
}

// bgraToRGBA converts a top-down 32-bit BGRA/BGRX buffer into an opaque RGBA
// image.
func bgraToRGBA(buf []byte, w, h int) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	n := min(len(buf), len(out.Pix))
	for i := 0; i+3 < n; i += 4 {
		out.Pix[i] = buf[i+2]
		out.Pix[i+1] = buf[i+1]
		out.Pix[i+2] = buf[i]
		out.Pix[i+3] = 0xFF
	}
	return out
}
