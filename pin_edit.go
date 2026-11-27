package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type pinOperation int

const (
	pinClockwise pinOperation = iota + 1
	pinCounterclockwise
	pinFlipX
	pinFlipY
	pinGray
	pinInvert
	pinCropToRegion
)

func transformPin(src *image.RGBA, operation pinOperation, crop image.Rectangle) *image.RGBA {
	size := src.Bounds().Size()
	dest := size
	switch operation {
	case pinClockwise, pinCounterclockwise:
		dest = image.Pt(size.Y, size.X)
	case pinCropToRegion:
		crop = crop.Add(src.Bounds().Min).Intersect(src.Bounds())
		if crop.Empty() {
			return src
		}
		out := image.NewRGBA(image.Rectangle{Max: crop.Size()})
		copyPixels(out, out.Bounds(), src, crop)
		return out
	}
	out := image.NewRGBA(image.Rectangle{Max: dest})
	for y := 0; y < size.Y; y++ {
		for x := 0; x < size.X; x++ {
			targetX, targetY := x, y
			switch operation {
			case pinClockwise:
				targetX, targetY = size.Y-1-y, x
			case pinCounterclockwise:
				targetX, targetY = y, size.X-1-x
			case pinFlipX:
				targetX = size.X - 1 - x
			case pinFlipY:
				targetY = size.Y - 1 - y
			}
			out.SetRGBA(targetX, targetY, src.RGBAAt(x+src.Bounds().Min.X, y+src.Bounds().Min.Y))
		}
	}
	return out
}

func filterPin(src *image.RGBA, gray, inverted bool) *image.RGBA {
	if !gray && !inverted {
		return src
	}
	bounds := src.Bounds()
	out := image.NewRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			pixel := src.RGBAAt(x, y)
			if gray {
				value := uint8((2126*int(pixel.R) + 7152*int(pixel.G) + 722*int(pixel.B) + 5000) / 10000)
				pixel.R, pixel.G, pixel.B = value, value, value
			}
			if inverted {
				pixel.R, pixel.G, pixel.B = pixel.A-pixel.R, pixel.A-pixel.G, pixel.A-pixel.B
			}
			out.SetRGBA(x, y, pixel)
		}
	}
	return out
}

func (p *pin) edit(operation pinOperation, crop image.Rectangle) {
	if p.win == nil || p.editing {
		return
	}
	p.editing = true
	p.endRecognition()
	source, gray, inverted, win := p.source, p.gray, p.inverted, p.win
	go func() {
		switch operation {
		case pinGray:
			gray = !gray
		case pinInvert:
			inverted = !inverted
		default:
			source = transformPin(source, operation, crop)
		}
		img := filterPin(source, gray, inverted)
		bitmap := ui.NewBitmap(img)
		win.Update(func() {
			if p.win != win {
				return
			}
			resized := img.Bounds().Size() != p.img.Bounds().Size()
			p.source, p.img, p.bmp = source, img, bitmap
			p.project = nil
			p.gray, p.inverted, p.editing = gray, inverted, false
			if resized {
				p.resize()
			}
			if operation != pinGray && operation != pinInvert {
				p.updateAsset()
			} else {
				p.app.pinsChanged()
			}
		})
	}()
}

func (p *pin) nudge(key ui.Key, big bool) {
	if p.win == nil {
		return
	}
	bounds := p.win.Bounds()
	step := 1
	if big {
		step = 10
	}
	switch key {
	case ui.KeyLeft:
		bounds.X -= step
	case ui.KeyRight:
		bounds.X += step
	case ui.KeyUp:
		bounds.Y -= step
	case ui.KeyDown:
		bounds.Y += step
	}
	p.win.SetBounds(bounds)
	p.app.pinsChanged()
}

func (p *pin) setPassthrough(on bool) {
	if p.win == nil || p.passthrough == on {
		return
	}
	p.passthrough = on
	p.win.SetIgnoreMouseEvents(on)
	p.win.Invalidate()
	p.app.pinsChanged()
}

func (a *app) unlockPinsItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "恢复所有贴图的鼠标操作", Click: func(*mygo.MenuItem, *mygo.Window) {
		for _, pinned := range a.pins {
			if pinned.passthrough {
				pinned.setPassthrough(false)
			}
		}
	}}
}

type pinCrop struct {
	start, end pt
	dragging   bool
}

func (p *pin) beginCrop() {
	if p.win == nil || p.editing {
		return
	}
	p.endRecognition()
	p.crop = &pinCrop{}
	p.win.Invalidate()
}

func (p *pin) endCrop() {
	p.crop = nil
	if p.win != nil {
		p.win.Invalidate()
	}
}

func (p *pin) finishCrop() {
	if p.crop == nil || p.win == nil {
		return
	}
	bounds := p.win.ContentBounds()
	crop := pinCropPixels(boxBetween(p.crop.start, p.crop.end), image.Pt(bounds.Width, bounds.Height), p.img.Bounds().Size())
	if crop.Empty() {
		return
	}
	p.endCrop()
	p.edit(pinCropToRegion, crop)
}

func pinCropPixels(region box, view, pixels image.Point) image.Rectangle {
	if region.empty() || view.X <= 0 || view.Y <= 0 {
		return image.Rectangle{}
	}
	sx, sy := float64(pixels.X)/float64(view.X), float64(pixels.Y)/float64(view.Y)
	return image.Rect(int(math.Floor(float64(region.X)*sx)), int(math.Floor(float64(region.Y)*sy)),
		int(math.Ceil(float64(region.maxX())*sx)), int(math.Ceil(float64(region.maxY())*sy))).Intersect(image.Rectangle{Max: pixels})
}

func (p *pin) cropInput(ev ui.InputEvent) bool {
	if p.crop == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		p.crop.start = pt{X: ev.X, Y: ev.Y}
		p.crop.end, p.crop.dragging = p.crop.start, true
	case ui.InputPointerMove, ui.InputPointerUp:
		if p.crop.dragging {
			p.crop.end = pt{X: ev.X, Y: ev.Y}
			p.crop.dragging = ev.Kind != ui.InputPointerUp
		}
	case ui.InputKeyDown:
		switch p.app.keys().shortcutAction(scopeCrop, ev) {
		case "apply-crop":
			p.finishCrop()
		case "pin-close":
			p.endCrop()
		}
	}
	return true
}

func paintPinCrop(p *ui.Painter, area ui.Rect, crop *pinCrop, hint string) {
	region := boxBetween(crop.start, crop.end).intersected(box{W: area.W, H: area.H}).rect()
	shade := ui.RGBA(0, 0, 0, 0.6)
	if region.W <= 0 || region.H <= 0 {
		p.Fill(area, shade, 0)
	} else {
		p.Fill(ui.Rect{W: area.W, H: region.Y}, shade, 0)
		p.Fill(ui.Rect{Y: region.Y + region.H, W: area.W, H: area.H - region.Y - region.H}, shade, 0)
		p.Fill(ui.Rect{Y: region.Y, W: region.X, H: region.H}, shade, 0)
		p.Fill(ui.Rect{X: region.X + region.W, Y: region.Y, W: area.W - region.X - region.W, H: region.H}, shade, 0)
		p.StrokeDashed(region, ui.RGB(255, 255, 255), 0, 1)
	}
	if area.W >= 190 && area.H >= 28 {
		width, _ := p.MeasureText(0, ui.Span{Text: hint, Size: 11})
		p.Fill(ui.Rect{X: 8, Y: area.H - 26, W: min(area.W-16, width+10), H: 22}, ui.RGBA(0, 0, 0, 0.8), 4)
		p.Text(13, area.H-24, hint, 11, ui.RGB(255, 255, 255))
	}
}

func (a *app) pasteAsPin() {
	at := mygo.Screen.CursorScreenPoint()
	scale := max(mygo.Screen.DisplayNearestPoint(at).ScaleFactor, 1)
	go func() {
		data := mygo.Clipboard.ReadImage()
		var img *image.RGBA
		var text string
		if len(data) > 0 {
			var err error
			img, err = decodePin(data)
			if err != nil {
				a.notify("剪贴板图片无法贴图", err.Error())
				return
			}
		} else {
			text = mygo.Clipboard.ReadText()
			if strings.TrimSpace(text) == "" {
				a.notify("剪贴板里没有图片或文字", "复制图片、文字或十六进制颜色后再贴图。")
				return
			}
			text = strings.ToValidUTF8(text, "�")
			img = renderPinText(text, float32(scale))
		}
		mygo.RunOnMain(func() {
			if pinned := a.pinImage(img, image.Pt(at.X, at.Y), scale, nil, text); pinned != nil && !a.capturing && a.sess == nil {
				pinned.win.Focus()
			}
		})
	}()
}

func decodePin(data []byte) (*image.RGBA, error) {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if int64(config.Width)*int64(config.Height) > 60_000_000 {
		return nil, errors.New("图片超过 6000 万像素")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return toRGBA(img), nil
}

func renderPinText(text string, scale float32) *image.RGBA {
	if swatch, ok := parseHexColor(strings.TrimSpace(text)); ok {
		return ui.Render(func(c *ui.Context) {
			theme := *c.Theme()
			theme.Background = ui.Transparent
			c.SetTheme(&theme)
			ui.Box(c).Fill().Draw(func(p *ui.Painter, area ui.Rect) {
				p.Fill(ui.Rect{W: area.W, H: area.H - 26}, swatch, 0)
				p.Fill(ui.Rect{Y: area.H - 26, W: area.W, H: 26}, ui.RGB(35, 38, 46), 0)
				p.Text(10, area.H-22, strings.ToUpper(strings.TrimSpace(text)), 13, ui.RGB(255, 255, 255))
			})
		}, 140, 100, scale)
	}
	const size = 16
	lines := pinTextLines(text, 384, 24, size)
	width := 0
	for _, line := range lines {
		width = max(width, int(math.Ceil(float64(textWidth(line, size)))))
	}
	return ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, area ui.Rect) {
			p.Fill(area, ui.RGB(248, 246, 229), 0)
			for index, line := range lines {
				p.Text(14, 10+float32(index)*23, line, size, ui.RGB(31, 34, 42))
			}
		})
	}, min(max(width+38, 100), 460), len(lines)*23+20, scale)
}

func pinTextLines(text string, maxWidth float32, limit int, size float32) []string {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", "    ").Replace(text)
	lines := []string{}
	start, width := 0, float32(0)
	for index, letter := range text {
		next := textWidth(string(letter), size)
		if letter != '\n' && width+next <= maxWidth {
			width += next
			continue
		}
		if len(lines) == limit-1 {
			return append(lines, "…")
		}
		lines = append(lines, text[start:index])
		start, width = index, next
		if letter == '\n' {
			start += utf8.RuneLen(letter)
			width = 0
		}
	}
	return append(lines, text[start:])
}
