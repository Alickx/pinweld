package main

import (
	"image"

	"snipaste/internal/screen"
)

// displayBox returns the area of a display in screen points, as a box.
func displayBox(d screen.Display) box {
	return box{
		X: float32(d.Bounds.Min.X),
		Y: float32(d.Bounds.Min.Y),
		W: float32(d.Bounds.Dx()),
		H: float32(d.Bounds.Dy()),
	}
}

// compose assembles the pixels of the screen region sel, at scale, from the
// shots of the displays it covers: the picture of a selection that spans
// several displays, as if the screens were one. Parts no display shows stay
// clear.
func compose(sel box, scale float64, shots []screen.Shot) *image.RGBA {
	if sel.empty() || scale <= 0 {
		return nil
	}
	w := max(int(round32(sel.W, scale)), 1)
	h := max(int(round32(sel.H, scale)), 1)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for _, shot := range shots {
		if shot.Image == nil {
			continue
		}
		part := sel.intersected(displayBox(shot.Display))
		if part.empty() {
			continue
		}
		dst := image.Rect(
			int(round32(part.X-sel.X, scale)),
			int(round32(part.Y-sel.Y, scale)),
			int(round32(part.maxX()-sel.X, scale)),
			int(round32(part.maxY()-sel.Y, scale)),
		).Intersect(out.Bounds())
		ds := shot.Display.Scale
		src := image.Rect(
			int(roundFloat(float64(part.X-float32(shot.Display.Bounds.Min.X))*ds)),
			int(roundFloat(float64(part.Y-float32(shot.Display.Bounds.Min.Y))*ds)),
			int(roundFloat(float64(part.maxX()-float32(shot.Display.Bounds.Min.X))*ds)),
			int(roundFloat(float64(part.maxY()-float32(shot.Display.Bounds.Min.Y))*ds)),
		).Intersect(shot.Image.Bounds())
		if dst.Empty() || src.Empty() {
			continue
		}
		if dst.Dx() == src.Dx() && dst.Dy() == src.Dy() {
			copyPixels(out, dst, shot.Image, src)
			continue
		}
		// Displays of different scales: resample this part at the
		// picture's scale, so that everything lines up in one grid.
		resamplePixels(out, dst, shot.Image, src)
	}
	return out
}

// round32 rounds v, scaled, to the nearest whole number.
func round32(v float32, scale float64) float64 { return roundFloat(float64(v) * scale) }

// roundFloat rounds v to the nearest whole number.
func roundFloat(v float64) float64 {
	if v < 0 {
		return -float64(int(-v + 0.5))
	}
	return float64(int(v + 0.5))
}

// copyPixels copies the pixels of src inside from into dst at to.
func copyPixels(dst *image.RGBA, to image.Rectangle, src *image.RGBA, from image.Rectangle) {
	width := min(to.Dx(), from.Dx())
	for y := 0; y < to.Dy() && y < from.Dy(); y++ {
		at := dst.PixOffset(to.Min.X, to.Min.Y+y)
		begin := src.PixOffset(from.Min.X, from.Min.Y+y)
		copy(dst.Pix[at:at+4*width], src.Pix[begin:begin+4*width])
	}
}

// resamplePixels stretches the pixels of src inside from into dst at to,
// blending the four pixels around each source point.
func resamplePixels(dst *image.RGBA, to image.Rectangle, src *image.RGBA, from image.Rectangle) {
	sx := float64(from.Dx()) / float64(to.Dx())
	sy := float64(from.Dy()) / float64(to.Dy())
	for y := 0; y < to.Dy(); y++ {
		fy := (float64(y)+0.5)*sy - 0.5
		y0 := int(fy)
		wy := fy - float64(y0)
		if y0 < 0 {
			y0, wy = 0, 0
		}
		y1 := min(y0+1, from.Dy()-1)
		for x := 0; x < to.Dx(); x++ {
			fx := (float64(x)+0.5)*sx - 0.5
			x0 := int(fx)
			wx := fx - float64(x0)
			if x0 < 0 {
				x0, wx = 0, 0
			}
			x1 := min(x0+1, from.Dx()-1)
			// The four pixels around the point, weighed by its distance
			// from them.
			a := src.Pix[src.PixOffset(from.Min.X+x0, from.Min.Y+y0):]
			b := src.Pix[src.PixOffset(from.Min.X+x1, from.Min.Y+y0):]
			c := src.Pix[src.PixOffset(from.Min.X+x0, from.Min.Y+y1):]
			d := src.Pix[src.PixOffset(from.Min.X+x1, from.Min.Y+y1):]
			out := dst.Pix[dst.PixOffset(to.Min.X+x, to.Min.Y+y):]
			for i := 0; i < 4; i++ {
				top := float64(a[i])*(1-wx) + float64(b[i])*wx
				bottom := float64(c[i])*(1-wx) + float64(d[i])*wx
				out[i] = uint8(top*(1-wy) + bottom*wy + 0.5)
			}
		}
	}
}
