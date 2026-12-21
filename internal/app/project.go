package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"math"
	"slices"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

type captureProject struct {
	base      *image.RGBA
	size      box
	scale     float32
	marks     []annot
	watermark *watermarkLayer
	radius    float32
	// Background is a whiteboard's paper. It is nil for a capture, whose
	// pixels are its own background.
	Background *boardBackground
	// beautified marks a base that already carries the global background and
	// shadow, so that copying it again does not frame the frame.
	beautified bool
}

func flatProject(img *image.RGBA, scale float64) *captureProject {
	scale = max(scale, 0.25)
	return &captureProject{base: img, scale: float32(scale), size: box{
		W: float32(float64(img.Bounds().Dx()) / scale), H: float32(float64(img.Bounds().Dy()) / scale),
	}}
}

func (p *captureProject) shot() screen.Shot {
	return screen.Shot{Display: screen.Display{Bounds: image.Rect(0, 0, int(math.Ceil(float64(p.size.W))), int(math.Ceil(float64(p.size.H)))),
		Scale: float64(p.scale)}, Image: p.base}
}

func (p *captureProject) render() *image.RGBA {
	if len(p.marks) == 0 && p.Background == nil && !p.watermark.active() {
		if p.radius > 0 {
			return roundImage(p.base, int(round32(p.radius, float64(p.scale))))
		}
		return p.base
	}
	marks := slices.Clone(p.marks)
	for index, mark := range marks {
		if effect := mark.mosaic(); effect.pixels != nil {
			mark.data = effect.withPixels(effect.pixels, mark.tool == toolMosaic || mark.tool == toolLens)
			marks[index] = mark
		}
	}
	layer := ui.Render(func(c *ui.Context) {
		theme := *c.Theme()
		theme.Background = ui.Transparent
		c.SetTheme(&theme)
		ui.Box(c).Fill().Draw(func(painter *ui.Painter, _ ui.Rect) {
			painter.Clip(p.size.rect(), 0, func() {
				if p.Background != nil {
					paintBoardBackground(painter, p.size, p.size, *p.Background, false)
				}
				paintAnnots(painter, marks, 0, 0)
				if p.watermark.active() {
					paintWatermark(painter, p.size, *p.watermark)
				}
			})
		})
	}, int(math.Ceil(float64(p.size.W))), int(math.Ceil(float64(p.size.H))), p.scale)
	out := image.NewRGBA(p.base.Bounds())
	copyPixels(out, out.Bounds(), p.base, p.base.Bounds())
	draw.Draw(out, out.Bounds(), layer, layer.Bounds().Min, draw.Over)
	applyRedactions(out, p.size, marks)
	if p.radius > 0 {
		return roundImage(out, int(round32(p.radius, float64(p.scale))))
	}
	return out
}

type projectFile struct {
	Version              int
	Width, Height, Scale float32
	Radius               float32 `json:",omitempty"`
	Base                 []byte  `json:",omitempty"`
	BaseAsset            string  `json:",omitempty"`
	Marks                []projectMark
	Watermark            *watermarkLayer  `json:",omitempty"`
	Background           *boardBackground `json:",omitempty"`
	Beautified           bool             `json:",omitempty"`
}

type projectMark struct {
	Tool            tool
	Color           ui.Color
	Width, Rotation float32
	From, To        pt
	Dashed          bool
	Points          strokePoints `json:",omitempty"`
	Pressure        []float32    `json:",omitempty"`
	Radius, Font    float32      `json:",omitempty"`
	Text            string       `json:",omitempty"`
	FontFamily      string       `json:",omitempty"`
	TextBox         bool         `json:",omitempty"`
	Number, Block   int          `json:",omitempty"`
	Sticker         stickerID    `json:",omitempty"`
	Effect          []byte       `json:",omitempty"`
	EffectAsset     string       `json:",omitempty"`
	// Image is a picture on a whiteboard, as PNG.
	Image      []byte `json:",omitempty"`
	ImageAsset string `json:",omitempty"`
}

const maxProjectMetaBytes = 32 << 20

func writeZipStored(zw *zip.Writer, name string, payload []byte) error {
	hdr := &zip.FileHeader{Name: name, Method: zip.Store}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = w.Write(payload)
	return err
}

func writeZipDeflated(zw *zip.Writer, name string, payload []byte) error {
	hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = w.Write(payload)
	return err
}

func (p *captureProject) encode() ([]byte, error) {
	if hasRedaction(p.marks) {
		return nil, errors.New("隐私打码后的图片不能保存为含原图的工程")
	}
	if len(p.marks) == 0 && p.radius == 0 && p.Background == nil && !p.watermark.active() {
		return nil, nil
	}
	base, err := encodeProjectPixels(p.base)
	if err != nil {
		return nil, err
	}
	var watermark *watermarkLayer
	if p.watermark.active() {
		wm := p.watermark.normalized()
		watermark = &wm
	}

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	if err := writeZipStored(zw, "base.png", base); err != nil {
		return nil, err
	}

	file := projectFile{
		Version:    1,
		Width:      p.size.W,
		Height:     p.size.H,
		Scale:      p.scale,
		Radius:     p.radius,
		BaseAsset:  "base.png",
		Watermark:  watermark,
		Background: p.Background,
		Beautified: p.beautified,
	}
	for idx, mark := range p.marks {
		text := mark.text()
		item := projectMark{Tool: mark.tool, Color: mark.color, Width: mark.width, Rotation: mark.rot,
			From: mark.from, To: mark.to, Dashed: mark.dashed, Points: mark.points(), Radius: mark.radius(),
			Text: text.value, Font: text.size, FontFamily: text.family, TextBox: text.boxed, Number: mark.number(), Sticker: mark.sticker()}
		if pen, ok := mark.data.(penStroke); ok {
			item.Pressure = pen.pressure
		}
		if effect, ok := mark.data.(mosaicMark); ok {
			item.Block, item.Points = effect.block, effect.points
			if effect.pixels != nil {
				raw, err := encodeProjectPixels(effect.pixels)
				if err != nil {
					return nil, err
				}
				name := fmt.Sprintf("effect-%d.png", idx)
				if err := writeZipStored(zw, name, raw); err != nil {
					return nil, err
				}
				item.EffectAsset = name
			}
		}
		if picture := mark.image(); picture.pixels != nil {
			raw, err := encodeProjectPixels(picture.pixels)
			if err != nil {
				return nil, err
			}
			name := fmt.Sprintf("image-%d.png", idx)
			if err := writeZipStored(zw, name, raw); err != nil {
				return nil, err
			}
			item.ImageAsset = name
		}
		file.Marks = append(file.Marks, item)
	}
	meta, err := json.Marshal(file)
	if err != nil {
		return nil, err
	}
	if err := writeZipDeflated(zw, "meta.json", meta); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func readZipAsset(files map[string]*zip.File, name string, maxBytes int64) ([]byte, error) {
	zf, ok := files[name]
	if !ok {
		return nil, errors.New("截图工程缺少图像资源")
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("截图工程资源过大")
	}
	return data, nil
}

func decodeProject(data []byte) (*captureProject, error) {
	invalid := errors.New("截图工程版本或数据无效")
	var file projectFile
	var assets map[string]*zip.File

	// Compact binary container (ZIP with meta.json + raw PNG entries) avoids
	// +33% Base64 expansion; fall back to legacy JSON for older project files.
	if len(data) >= 4 && data[0] == 'P' && data[1] == 'K' && data[2] == 3 && data[3] == 4 {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		assets = make(map[string]*zip.File, len(zr.File))
		for _, f := range zr.File {
			assets[f.Name] = f
		}
		meta, err := readZipAsset(assets, "meta.json", maxProjectMetaBytes)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(meta, &file); err != nil {
			return nil, err
		}
	} else {
		if err := json.Unmarshal(data, &file); err != nil {
			return nil, err
		}
	}
	if file.Version != 1 || file.Width <= 0 || file.Height <= 0 || file.Width > 32768 || file.Height > 32768 ||
		file.Scale < 0.25 || file.Scale > 8 || file.Radius < 0 || file.Radius > 512 || len(file.Marks) > 10000 ||
		!validBoardBackground(file.Background) || !validWatermarkLayer(file.Watermark) {
		return nil, invalid
	}
	loadPixels := func(inline []byte, assetName string, limit int) (*image.RGBA, error) {
		if assetName != "" && assets != nil {
			raw, err := readZipAsset(assets, assetName, int64(max(len(data), 1<<20))*2)
			if err != nil {
				return nil, err
			}
			return decodeProjectPixels(raw, limit)
		}
		return decodeProjectPixels(inline, limit)
	}
	base, err := loadPixels(file.Base, file.BaseAsset, imagePixelLimit)
	if err != nil {
		return nil, err
	}
	if base.Bounds().Size() != image.Pt(max(1, int(round32(file.Width, float64(file.Scale)))), max(1, int(round32(file.Height, float64(file.Scale))))) {
		return nil, invalid
	}
	var watermark *watermarkLayer
	if file.Watermark.active() {
		wm := file.Watermark.normalized()
		watermark = &wm
	}
	result := &captureProject{base: base, size: box{W: file.Width, H: file.Height}, scale: file.Scale, radius: file.Radius,
		watermark: watermark, Background: file.Background, beautified: file.Beautified}
	effectPixels := 0
	for _, item := range file.Marks {
		if item.Tool <= toolSelect || item.Tool >= toolCount || item.Tool == toolEraser || item.Tool == toolRedact || item.Width < 0 || item.Width > 128 ||
			abs(item.Rotation) > 360 || len(item.Text) > 1<<20 || len(item.FontFamily) > 1024 || len(item.Points) > 500000 ||
			item.Font < 0 || item.Font > 200 || item.Radius < 0 || item.Radius > 512 || !validMarkPoint(item.From) || !validMarkPoint(item.To) {
			return nil, invalid
		}
		for _, point := range item.Points {
			if !validMarkPoint(point) {
				return nil, invalid
			}
		}
		if len(item.Pressure) > 0 {
			if !pressureBrush(item.Tool) || len(item.Pressure) != len(item.Points) {
				return nil, invalid
			}
			for _, pressure := range item.Pressure {
				if !(pressure > 0 && pressure <= 1) {
					return nil, invalid
				}
			}
		}
		mark := annot{tool: item.Tool, color: item.Color, width: item.Width, from: item.From, to: item.To, rot: item.Rotation, dashed: item.Dashed}
		switch mark.tool {
		case toolRect:
			mark.data = cornerRadius(item.Radius)
		case toolText, toolWatermark:
			bounds := boxBetween(item.From, item.To)
			if item.TextBox && (item.Tool != toolText || bounds.W < textBoxMinSide || bounds.H < textBoxMinSide) {
				return nil, invalid
			}
			mark.data = (textMark{value: item.Text, size: item.Font, family: item.FontFamily, boxed: item.TextBox}).laidOut(bounds)
		case toolNumber:
			mark.data = badgeNumber(item.Number)
		case toolPen, toolMarker, toolPolyline:
			mark.data = item.Points
			if len(item.Pressure) > 0 {
				mark.data = penStroke{points: item.Points, pressure: item.Pressure}
				mark.cachePenInk()
			}
		case toolSticker:
			if item.Sticker < 0 || int(item.Sticker) >= len(stickers) {
				return nil, invalid
			}
			mark.data = item.Sticker
		case toolMosaic, toolBlur, toolLens, toolRepair:
			if item.Block < 0 || item.Block > 128 {
				return nil, invalid
			}
			if len(item.Effect) == 0 && item.EffectAsset == "" {
				mark.data = mosaicMark{block: item.Block, points: item.Points}
				break
			}
			pixels, err := loadPixels(item.Effect, item.EffectAsset, imagePixelLimit-effectPixels)
			if err != nil {
				return nil, err
			}
			effectPixels += pixels.Bounds().Dx() * pixels.Bounds().Dy()
			if effectPixels > 60_000_000 {
				return nil, invalid
			}
			mark.data = (mosaicMark{block: item.Block, points: item.Points}).withPixels(pixels, mark.tool == toolMosaic || mark.tool == toolLens)
		case toolImage:
			if len(item.Image) == 0 && item.ImageAsset == "" {
				return nil, invalid
			}
			pixels, err := loadPixels(item.Image, item.ImageAsset, imagePixelLimit-effectPixels)
			if err != nil {
				return nil, err
			}
			effectPixels += pixels.Bounds().Dx() * pixels.Bounds().Dy()
			if effectPixels > imagePixelLimit {
				return nil, invalid
			}
			mark.data = imageMark{pixels: pixels, bitmap: ui.NewBitmap(pixels)}
		}
		result.marks = append(result.marks, mark)
	}
	return result, nil
}

func validMarkPoint(point pt) bool { return abs(point.X) <= 100000 && abs(point.Y) <= 100000 }

func encodeProjectPixels(img *image.RGBA) ([]byte, error) {
	var output bytes.Buffer
	stored := &image.NRGBA{Pix: img.Pix, Stride: img.Stride, Rect: img.Rect}
	if err := png.Encode(&output, stored); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func decodeProjectPixels(data []byte, limit int) (*image.RGBA, error) {
	return readProjectPixels(bytes.NewReader(data), limit)
}

func readProjectPixels(input io.ReadSeeker, limit int) (*image.RGBA, error) {
	config, err := png.DecodeConfig(input)
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > limit/config.Height {
		return nil, errors.New("图片超过像素上限")
	}
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	source, err := png.Decode(input)
	if err != nil {
		return nil, err
	}
	if pixels, ok := source.(*image.NRGBA); ok {
		for index := 0; index+3 < len(pixels.Pix); index += 4 {
			if max(pixels.Pix[index], pixels.Pix[index+1], pixels.Pix[index+2]) > pixels.Pix[index+3] {
				return nil, errors.New("图片包含无效的透明像素")
			}
		}
		return &image.RGBA{Pix: pixels.Pix, Stride: pixels.Stride, Rect: pixels.Rect}, nil
	}
	return toRGBA(source), nil
}
