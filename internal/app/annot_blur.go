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

func gaussianBlur(src *image.RGBA, sigma float64) *image.RGBA {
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
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			at := rotated(pt{X: region.X + (float32(x)+0.5)*region.W/float32(width),
				Y: region.Y + (float32(y)+0.5)*region.H/float32(height)}, center, angle)
			px := min(max(int(float64(at.X-halo.X)*scale), 0), filtered.Bounds().Dx()-1)
			py := min(max(int(float64(at.Y-halo.Y)*scale), 0), filtered.Bounds().Dy()-1)
			out.SetRGBA(x, y, filtered.RGBAAt(px, py))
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
