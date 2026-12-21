package app

import (
	"image"
	"math"

	"pinweld/internal/screen"
)

var blurStrengths = [...]int{3, 6, 10}

// blurBaker is the Gaussian blur pixel generator, replaceable in tests to
// count invocations or control asynchronous completion.
var blurBaker = bakeBlur

func startBlur(s *session, mark *annot) {
	strength := s.blurStrength
	if strength == 0 {
		strength = defaultBlurStrength
	}
	mark.data = mosaicMark{block: strength}
}

// gaussianBlur approximates a 2D Gaussian blur in O(W*H) time independent of
// sigma via 3 passes of separable sliding-window box blur (Peter Kovesi's
// variance-matched box widths), falling back to exact small-kernel convolution
// for tiny sub-pixel sigmas.
func gaussianBlur(src *image.RGBA, sigma float64) *image.RGBA {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 || sigma <= 0 {
		return src
	}
	if sigma < 0.8 {
		return gaussianBlurSmall(src, sigma)
	}
	radii := boxBlurRadii(sigma)
	a := image.NewRGBA(image.Rect(0, 0, w, h))
	b := image.NewRGBA(image.Rect(0, 0, w, h))
	copyPixels(a, a.Bounds(), src, bounds)
	for _, r := range radii {
		if r <= 0 {
			continue
		}
		boxBlurH(a, b, r)
		boxBlurV(b, a, r)
	}
	if bounds.Min != (image.Point{}) {
		a.Rect = bounds
	}
	return a
}

func boxBlurRadii(sigma float64) [3]int {
	wIdeal := math.Sqrt(12*sigma*sigma/3.0 + 1)
	wl := int(math.Floor(wIdeal))
	if wl%2 == 0 {
		wl--
	}
	if wl < 1 {
		wl = 1
	}
	wu := wl + 2
	mIdeal := (12*sigma*sigma - float64(3*wl*wl) - float64(12*wl) - 9) / float64(-4*wl - 4)
	m := int(math.Round(mIdeal))
	var radii [3]int
	for i := 0; i < 3; i++ {
		if i < m {
			radii[i] = (wl - 1) / 2
		} else {
			radii[i] = (wu - 1) / 2
		}
	}
	return radii
}

func boxBlurH(src, dst *image.RGBA, r int) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	div := uint32(2*r + 1)
	half := div / 2
	for y := 0; y < h; y++ {
		sRow := src.Pix[y*src.Stride : y*src.Stride+w*4]
		dRow := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
		var sR, sG, sB, sA uint32
		// Initialize window centered at x = 0 with edge clamping.
		sR = uint32(sRow[0]) * uint32(r+1)
		sG = uint32(sRow[1]) * uint32(r+1)
		sB = uint32(sRow[2]) * uint32(r+1)
		sA = uint32(sRow[3]) * uint32(r+1)
		for i := 1; i <= r; i++ {
			idx := min(i, w-1) * 4
			sR += uint32(sRow[idx+0])
			sG += uint32(sRow[idx+1])
			sB += uint32(sRow[idx+2])
			sA += uint32(sRow[idx+3])
		}
		for x := 0; x < w; x++ {
			off := x * 4
			dRow[off+0] = uint8((sR + half) / div)
			dRow[off+1] = uint8((sG + half) / div)
			dRow[off+2] = uint8((sB + half) / div)
			dRow[off+3] = uint8((sA + half) / div)

			rem := max(x-r, 0) * 4
			add := min(x+r+1, w-1) * 4
			sR += uint32(sRow[add+0]) - uint32(sRow[rem+0])
			sG += uint32(sRow[add+1]) - uint32(sRow[rem+1])
			sB += uint32(sRow[add+2]) - uint32(sRow[rem+2])
			sA += uint32(sRow[add+3]) - uint32(sRow[rem+3])
		}
	}
}

func boxBlurV(src, dst *image.RGBA, r int) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	div := uint32(2*r + 1)
	half := div / 2
	sStride, dStride := src.Stride, dst.Stride
	sPix, dPix := src.Pix, dst.Pix
	for x := 0; x < w; x++ {
		xOff := x * 4
		var sR, sG, sB, sA uint32
		sR = uint32(sPix[xOff+0]) * uint32(r+1)
		sG = uint32(sPix[xOff+1]) * uint32(r+1)
		sB = uint32(sPix[xOff+2]) * uint32(r+1)
		sA = uint32(sPix[xOff+3]) * uint32(r+1)
		for i := 1; i <= r; i++ {
			idx := min(i, h-1)*sStride + xOff
			sR += uint32(sPix[idx+0])
			sG += uint32(sPix[idx+1])
			sB += uint32(sPix[idx+2])
			sA += uint32(sPix[idx+3])
		}
		for y := 0; y < h; y++ {
			off := y*dStride + xOff
			dPix[off+0] = uint8((sR + half) / div)
			dPix[off+1] = uint8((sG + half) / div)
			dPix[off+2] = uint8((sB + half) / div)
			dPix[off+3] = uint8((sA + half) / div)

			rem := max(y-r, 0)*sStride + xOff
			add := min(y+r+1, h-1)*sStride + xOff
			sR += uint32(sPix[add+0]) - uint32(sPix[rem+0])
			sG += uint32(sPix[add+1]) - uint32(sPix[rem+1])
			sB += uint32(sPix[add+2]) - uint32(sPix[rem+2])
			sA += uint32(sPix[add+3]) - uint32(sPix[rem+3])
		}
	}
}

func gaussianBlurSmall(src *image.RGBA, sigma float64) *image.RGBA {
	bounds := src.Bounds()
	radius := int(math.Ceil(3 * sigma))
	weights := make([]float64, 2*radius+1)
	var total float64
	for index := range weights {
		x := float64(index-radius) / sigma
		weights[index] = math.Exp(-x * x / 2)
		total += weights[index]
	}
	for index := range weights {
		weights[index] /= total
	}
	mid := image.NewRGBA(bounds)
	out := image.NewRGBA(bounds)
	for pass := 0; pass < 2; pass++ {
		input, output := src, mid
		if pass == 1 {
			input, output = mid, out
		}
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				var sum [4]float64
				for index, weight := range weights {
					px, py := x, y
					if pass == 0 {
						px = min(max(x+index-radius, bounds.Min.X), bounds.Max.X-1)
					} else {
						py = min(max(y+index-radius, bounds.Min.Y), bounds.Max.Y-1)
					}
					pixel := input.Pix[input.PixOffset(px, py):]
					for channel := range sum {
						sum[channel] += float64(pixel[channel]) * weight
					}
				}
				pixel := output.Pix[output.PixOffset(x, y):]
				for channel, value := range sum {
					pixel[channel] = uint8(value + 0.5)
				}
			}
		}
	}
	return out
}

func bakeBlur(mark annot, shots []screen.Shot) *image.RGBA {
	region := mark.mosaicArea()
	if region.empty() {
		return nil
	}
	center, angle := mark.center(), mark.rot
	strength := float32(mark.mosaic().block)
	halo := rotatedBox(region.grow(3*strength+2), center, angle)
	scale := min(1, math.Sqrt(360000/float64(halo.W*halo.H)))
	base := compose(halo, scale, shots)
	if base == nil {
		return nil
	}
	filtered := gaussianBlur(base, max(float64(strength)*scale, 0.6))
	width, height := max(int(round32(region.W, scale)), 1), max(int(round32(region.H, scale)), 1)
	out := image.NewRGBA(image.Rect(0, 0, width, height))

	fBounds := filtered.Bounds()
	maxFX, maxFY := fBounds.Dx()-1, fBounds.Dy()-1
	fPix, fStride := filtered.Pix, filtered.Stride
	oPix, oStride := out.Pix, out.Stride

	sinA, cosA := math.Sincos(float64(angle) * math.Pi / 180)
	stepX := float64(region.W) / float64(width)
	stepY := float64(region.H) / float64(height)
	origX := float64(region.X) + 0.5*stepX - float64(center.X)
	origY := float64(region.Y) + 0.5*stepY - float64(center.Y)
	cxHalo := float64(center.X - halo.X)
	cyHalo := float64(center.Y - halo.Y)

	for y := 0; y < height; y++ {
		dy := origY + float64(y)*stepY
		rowBaseX := cxHalo - dy*sinA
		rowBaseY := cyHalo + dy*cosA
		oRow := oPix[y*oStride : y*oStride+width*4]
		for x := 0; x < width; x++ {
			dx := origX + float64(x)*stepX
			px := min(max(int((rowBaseX+dx*cosA)*scale), 0), maxFX)
			py := min(max(int((rowBaseY+dx*sinA)*scale), 0), maxFY)
			srcOff := py*fStride + px*4
			dstOff := x * 4
			oRow[dstOff+0] = fPix[srcOff+0]
			oRow[dstOff+1] = fPix[srcOff+1]
			oRow[dstOff+2] = fPix[srcOff+2]
			oRow[dstOff+3] = fPix[srcOff+3]
		}
	}
	return out
}

func (s *session) bakeBlurAsync(mark annot, apply func(annot)) {
	shots := s.shots()
	work := func() annot {
		payload := mark.mosaic()
		mark.data = payload.withPixels(blurBaker(mark, shots), false)
		return mark
	}
	if s.active == nil || s.active.win == nil {
		apply(work())
		return
	}
	host, win := s.active, s.active.win
	s.blurBusy = true
	s.flash("正在生成高斯模糊…")
	s.refresh(nil)
	go func() {
		result := work()
		win.Update(func() {
			if host.win != win {
				return
			}
			s.blurBusy = false
			apply(result)
			s.flash("高斯模糊已更新")
			s.refresh(nil)
		})
	}()
}

// startPendingNumericBlur asynchronously rebakes a selected Gaussian blur
// annotation after a numeric commit and atomically applies block + bitmap
// together with a single undo step, guarded by a monotonic token so canceled
// or stale completions cannot mutate the session.
func (s *session) startPendingNumericBlur(target numericTarget, candidate annot, nextVal float32, afterAction *tbItem) {
	s.numEffectSeq++
	token := s.numEffectSeq
	pending := &pendingNumericEffect{
		token:       token,
		target:      target,
		mark:        candidate,
		afterAction: afterAction,
	}
	s.numEffect = pending
	shots := s.shots()
	finish := func(pixels *image.RGBA) {
		if s.numEffect == nil || s.numEffect.token != token {
			return
		}
		s.numEffect = nil
		s.blurBusy = false
		idx := target.selectedIndex
		if pixels != nil && idx >= 0 && idx < len(s.annots.list) && s.annots.list[idx].tool == toolBlur {
			payload := candidate.mosaic()
			candidate.data = payload.withPixels(pixels, false)
			s.recordToolNumericMemory(target.tool, target.kind, nextVal)
			s.annots.begin()
			s.annots.list[idx] = candidate
			s.flash("高斯模糊已更新")
		}
		if afterAction != nil && s.active != nil {
			s.active.act(*afterAction)
			return
		}
		s.refresh(nil)
	}
	if s.active == nil || s.active.win == nil {
		finish(blurBaker(candidate, shots))
		return
	}
	host, win := s.active, s.active.win
	s.blurBusy = true
	s.flash("正在生成高斯模糊…")
	s.refresh(nil)
	go func() {
		pixels := blurBaker(candidate, shots)
		win.Update(func() {
			if host.win != win {
				return
			}
			finish(pixels)
		})
	}()
}
