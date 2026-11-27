package main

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
	background                  color.NRGBA
	wallpaper                   *image.RGBA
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
	margin := opts.padding
	if opts.shadow {
		margin = max(margin, 22)
	}
	width, height := size.X+2*margin, size.Y+2*margin
	if ratio := opts.ratio; ratio.X > 0 && ratio.Y > 0 {
		factor := max((width+ratio.X-1)/ratio.X, (height+ratio.Y-1)/ratio.Y)
		width, height = factor*ratio.X, factor*ratio.Y
	}
	if width <= 0 || height <= 0 || width > 32768 || height > 32768 || int64(width)*int64(height) > imagePixelLimit {
		return nil, errors.New("合成图片超过尺寸上限（6000 万像素）")
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(out, out.Bounds(), image.NewUniform(opts.background), image.Point{}, draw.Src)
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
			paintShadow(out, dest.Add(image.Pt(0, 5)), opts.radius)
		}
		source = roundImage(source, opts.radius)
		draw.Draw(out, dest, source, source.Bounds().Min, draw.Over)
	}
	return out, nil
}

func paintShadow(out *image.RGBA, shadow image.Rectangle, radius int) {
	radius = min(radius, shadow.Dx()/2, shadow.Dy()/2)
	area := shadow.Inset(-17).Intersect(out.Bounds())
	core := shadow.Inset(radius)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			dx, dy := max(core.Min.X-x, x-core.Max.X, 0), max(core.Min.Y-y, y-core.Max.Y, 0)
			distance := max(math.Hypot(float64(dx), float64(dy))-float64(radius), 0)
			alpha := uint16(100 * math.Exp(-distance*distance/60))
			pixel := out.RGBAAt(x, y)
			factor := 255 - alpha
			out.SetRGBA(x, y, color.RGBA{R: uint8(uint16(pixel.R) * factor / 255), G: uint8(uint16(pixel.G) * factor / 255),
				B: uint8(uint16(pixel.B) * factor / 255), A: uint8(alpha + uint16(pixel.A)*factor/255)})
		}
	}
}
