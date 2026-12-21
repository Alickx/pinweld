package app

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
)

const imagePixelLimit = 60_000_000

type canvasOptions struct {
	padding, radius             int
	ratio                       image.Point
	shadow, balance, horizontal bool
	shadowBlur, shadowShift     int
	shadowAlpha                 float64
	background                  color.NRGBA
	gradient                    *[2]color.NRGBA
	wallpaper                   *image.RGBA
}

// fillBackground paints the paper of a canvas: a gradient from the top left
// to the bottom right, a flat color, or nothing at all.
func fillBackground(out *image.RGBA, opts canvasOptions) {
	if gradient := opts.gradient; gradient != nil {
		bounds := out.Bounds()
		w, h := bounds.Dx(), bounds.Dy()
		if w <= 0 || h <= 0 {
			return
		}
		denomW := float64(max(w-1, 1)) * 2
		denomH := float64(max(h-1, 1)) * 2
		left, right := gradient[0], gradient[1]
		lR, lG, lB, lA := float64(left.R), float64(left.G), float64(left.B), float64(left.A)
		dR := float64(right.R) - lR
		dG := float64(right.G) - lG
		dB := float64(right.B) - lB
		dA := float64(right.A) - lA
		stepR, stepG, stepB, stepA := dR/denomW, dG/denomW, dB/denomW, dA/denomW
		for y := 0; y < h; y++ {
			ty := float64(y) / denomH
			r := lR + dR*ty + 0.5
			g := lG + dG*ty + 0.5
			b := lB + dB*ty + 0.5
			a := lA + dA*ty + 0.5
			row := out.Pix[y*out.Stride : y*out.Stride+w*4]
			for x := 0; x < w; x++ {
				off := x * 4
				row[off+0] = uint8(r)
				row[off+1] = uint8(g)
				row[off+2] = uint8(b)
				row[off+3] = uint8(a)
				r += stepR
				g += stepG
				b += stepB
				a += stepA
			}
		}
		return
	}
	draw.Draw(out, out.Bounds(), image.NewUniform(opts.background), image.Point{}, draw.Src)
}

func roundImage(src *image.RGBA, radius int) *image.RGBA {
	if radius <= 0 {
		return src
	}
	out := image.NewRGBA(src.Bounds())
	copyPixels(out, out.Bounds(), src, src.Bounds())
	width, height := out.Bounds().Dx(), out.Bounds().Dy()
	radius = min(radius, width/2, height/2)
	for dy := 0; dy < radius; dy++ {
		for dx := 0; dx < radius; dx++ {
			alpha := min(max(float64(radius)+0.5-math.Hypot(float64(radius-dx)-0.5, float64(radius-dy)-0.5), 0), 1)
			for _, y := range [...]int{dy, height - 1 - dy} {
				for _, x := range [...]int{dx, width - 1 - dx} {
					at := out.PixOffset(out.Rect.Min.X+x, out.Rect.Min.Y+y)
					for channel := range 4 {
						out.Pix[at+channel] = uint8(float64(out.Pix[at+channel])*alpha + 0.5)
					}
				}
			}
		}
	}
	return out
}

func visibleBounds(img *image.RGBA) image.Rectangle {
	bounds := img.Bounds()
	visible := image.Rectangle{Min: bounds.Max, Max: bounds.Min}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			if img.Pix[img.PixOffset(x, y)+3] > 12 {
				visible.Min.X, visible.Min.Y = min(visible.Min.X, x), min(visible.Min.Y, y)
				visible.Max.X, visible.Max.Y = max(visible.Max.X, x+1), max(visible.Max.Y, y+1)
			}
		}
	}
	if visible.Empty() {
		return bounds
	}
	return visible
}

// margin returns the paper around the pictures: the padding, or more when a
// soft shadow needs room to fade out.
func (opts canvasOptions) margin() int {
	margin := opts.padding
	if opts.shadow {
		if opts.shadowBlur <= 0 {
			margin = max(margin, 22)
		} else {
			shift := opts.shadowShift
			if shift <= 0 {
				shift = 5
			}
			margin = max(margin, opts.shadowBlur+shift+4)
		}
	}
	return margin
}

func buildCanvas(images []*image.RGBA, opts canvasOptions) (*image.RGBA, error) {
	if len(images) == 0 {
		return nil, nil
	}
	var size image.Point
	gap := opts.padding / 2
	regions := make([]image.Rectangle, len(images))
	for index, img := range images {
		bounds := img.Bounds()
		if opts.balance {
			bounds = visibleBounds(img)
		}
		regions[index] = bounds
		if opts.horizontal {
			size.X, size.Y = size.X+bounds.Dx(), max(size.Y, bounds.Dy())
		} else {
			size.X, size.Y = max(size.X, bounds.Dx()), size.Y+bounds.Dy()
		}
	}
	if opts.horizontal {
		size.X += gap * (len(images) - 1)
	} else {
		size.Y += gap * (len(images) - 1)
	}
	margin := opts.margin()
	width, height := size.X+2*margin, size.Y+2*margin
	if ratio := opts.ratio; ratio.X > 0 && ratio.Y > 0 {
		factor := max((width+ratio.X-1)/ratio.X, (height+ratio.Y-1)/ratio.Y)
		width, height = factor*ratio.X, factor*ratio.Y
	}
	if width <= 0 || height <= 0 || width > 32768 || height > 32768 || int64(width)*int64(height) > imagePixelLimit {
		return nil, errors.New("合成图片超过尺寸上限（6000 万像素）")
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	fillBackground(out, opts)
	if bg := opts.wallpaper; bg != nil {
		bounds := bg.Bounds()
		crop := bounds.Size()
		if optsRatio := float64(width) / float64(height); float64(crop.X)/float64(crop.Y) > optsRatio {
			crop.X = max(1, int(float64(crop.Y)*optsRatio))
		} else {
			crop.Y = max(1, int(float64(crop.X)/optsRatio))
		}
		offset := bounds.Min.Add(bounds.Size().Sub(crop).Div(2))
		xdraw.ApproxBiLinear.Scale(out, out.Bounds(), bg, image.Rectangle{Min: offset, Max: offset.Add(crop)}, xdraw.Over, nil)
	}
	pos := image.Pt(margin, margin)
	if opts.balance {
		pos = out.Bounds().Size().Sub(size).Div(2)
	}
	for index, img := range images {
		source := img
		if bounds := regions[index]; bounds != img.Bounds() {
			source = img.SubImage(bounds).(*image.RGBA)
		}
		at, dims := pos, source.Bounds().Size()
		if opts.horizontal {
			if opts.balance {
				at.Y += (size.Y - dims.Y) / 2
			}
			pos.X += dims.X + gap
		} else {
			if opts.balance {
				at.X += (size.X - dims.X) / 2
			}
			pos.Y += dims.Y + gap
		}
		dest := image.Rectangle{Min: at, Max: at.Add(dims)}
		if opts.shadow {
			blur, shift, opacity := opts.shadowBlur, opts.shadowShift, opts.shadowAlpha
			if blur <= 0 {
				blur = 17
			}
			if shift <= 0 {
				shift = 5
			}
			if opacity <= 0 {
				opacity = 100.0 / 255
			}
			var opaqueSkip image.Rectangle
			if source.Opaque() {
				opaqueSkip = dest.Inset(min(opts.radius, dest.Dx()/2, dest.Dy()/2))
			}
			paintSoftShadowMasked(out, dest.Add(image.Pt(0, shift)), opaqueSkip, opts.radius, blur, opacity)
		}
		source = roundImage(source, opts.radius)
		draw.Draw(out, dest, source, source.Bounds().Min, draw.Over)
	}
	return out, nil
}

// paintSoftShadow darkens what is under a rounded rectangle with a shadow
// that fades out over blur pixels. A small blur makes the tight shadow of a
// pasted card; a larger one makes the wide, soft shadow of a window on a
// rendered background.
func paintSoftShadow(out *image.RGBA, shadow image.Rectangle, radius, blur int, opacity float64) {
	paintSoftShadowMasked(out, shadow, image.Rectangle{}, radius, blur, opacity)
}

func paintSoftShadowMasked(out *image.RGBA, shadow, opaqueSkip image.Rectangle, radius, blur int, opacity float64) {
	if opacity <= 0 {
		return
	}
	radius = min(radius, shadow.Dx()/2, shadow.Dy()/2)
	area := shadow.Inset(-blur).Intersect(out.Bounds())
	if area.Empty() {
		return
	}
	core := shadow.Inset(radius)
	sigma := max(float64(blur)/3, 0.5)
	falloff := 2 * sigma * sigma
	alphaMax := math.Min(opacity, 1) * 255
	baseAlpha := uint16(alphaMax)
	if baseAlpha == 0 {
		return
	}

	maxDX := max(core.Min.X-area.Min.X, area.Max.X-1-core.Max.X, 0)
	maxDY := max(core.Min.Y-area.Min.Y, area.Max.Y-1-core.Max.Y, 0)
	maxD := max(maxDX, maxDY)

	// 1D LUT covers the 4 straight sides (dx==0 or dy==0) without Hypot/Exp.
	lut1D := make([]uint16, maxD+1)
	for d := 0; d <= maxD; d++ {
		dist := max(float64(d)-float64(radius), 0)
		lut1D[d] = uint16(alphaMax * math.Exp(-dist*dist/falloff))
	}
	// Small symmetric corner LUT covers all 4 corners (dx>0 && dy>0).
	cornerStride := maxDX + 1
	var cornerLUT []uint16
	if maxDX > 0 && maxDY > 0 {
		cornerLUT = make([]uint16, (maxDY+1)*cornerStride)
		for dy := 1; dy <= maxDY; dy++ {
			rowOff := dy * cornerStride
			fdy := float64(dy)
			for dx := 1; dx <= maxDX; dx++ {
				dist := max(math.Hypot(float64(dx), fdy)-float64(radius), 0)
				cornerLUT[rowOff+dx] = uint16(alphaMax * math.Exp(-dist*dist/falloff))
			}
		}
	}

	hasSkip := !opaqueSkip.Empty()
	skipMinX, skipMaxX := opaqueSkip.Min.X, opaqueSkip.Max.X
	skipMinY, skipMaxY := opaqueSkip.Min.Y, opaqueSkip.Max.Y
	pix := out.Pix
	rectMinX, rectMinY := out.Rect.Min.X, out.Rect.Min.Y
	stride := out.Stride

	for y := area.Min.Y; y < area.Max.Y; y++ {
		dy := max(core.Min.Y-y, y-core.Max.Y, 0)
		rowOff := (y - rectMinY) * stride
		skipRow := hasSkip && y >= skipMinY && y < skipMaxY
		cornerRow := dy * cornerStride

		for x := area.Min.X; x < area.Max.X; x++ {
			if skipRow && x >= skipMinX && x < skipMaxX {
				x = skipMaxX - 1
				continue
			}
			dx := max(core.Min.X-x, x-core.Max.X, 0)
			var alpha uint16
			switch {
			case dx == 0 && dy == 0:
				alpha = baseAlpha
			case dy == 0:
				alpha = lut1D[dx]
			case dx == 0:
				alpha = lut1D[dy]
			default:
				alpha = cornerLUT[cornerRow+dx]
			}
			if alpha == 0 {
				continue
			}
			off := rowOff + (x-rectMinX)*4
			factor := 255 - alpha
			pix[off+0] = uint8(uint16(pix[off+0]) * factor / 255)
			pix[off+1] = uint8(uint16(pix[off+1]) * factor / 255)
			pix[off+2] = uint8(uint16(pix[off+2]) * factor / 255)
			pix[off+3] = uint8(alpha + uint16(pix[off+3])*factor/255)
		}
	}
}
