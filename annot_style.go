package main

import (
	"encoding/hex"
	"strings"

	"github.com/egoist/mygo/ui"
)

func parseHexColor(value string) (ui.Color, bool) {
	if !strings.HasPrefix(value, "#") {
		return ui.Color{}, false
	}
	digits := value[1:]
	if len(digits) == 3 || len(digits) == 4 {
		var expanded strings.Builder
		for _, digit := range digits {
			expanded.WriteRune(digit)
			expanded.WriteRune(digit)
		}
		digits = expanded.String()
	}
	if len(digits) != 6 && len(digits) != 8 {
		return ui.Color{}, false
	}
	data, err := hex.DecodeString(digits)
	if err != nil {
		return ui.Color{}, false
	}
	swatch := ui.RGB(data[0], data[1], data[2])
	if len(data) == 4 {
		swatch.A = data[3]
	}
	return swatch, true
}

func (p prefs) swatches() [len(palette)]ui.Color {
	colors := palette
	for index, value := range p.CustomColors {
		if swatch, ok := parseHexColor(strings.TrimSpace(value)); ok {
			swatch.A = 255
			colors[index] = swatch
		}
	}
	return colors
}

func (e *editor) effectivePalette() [len(palette)]ui.Color {
	if e.swatches[0].A == 0 {
		return palette
	}
	return e.swatches
}

func hasDash(kind tool) bool {
	switch kind {
	case toolRect, toolEllipse, toolArrow, toolLine, toolPolyline, toolPen, toolMarker:
		return true
	}
	return false
}

type markStyle struct {
	tool                tool
	color               ui.Color
	width, font, corner float32
	block               int
	shape               mosaicShape
	dashed              bool
	sticker             stickerID
}

func (e *editor) currentStyle() (markStyle, int) {
	if index := e.annots.selected(); index >= 0 && e.tool == toolSelect {
		mark := e.annots.list[index]
		payload := mark.mosaic()
		shape := mosaicBox
		if len(payload.points) != 0 {
			shape = mosaicBrush
		}
		return markStyle{tool: mark.tool, color: mark.color, width: mark.width, font: mark.text().size,
			corner: mark.radius(), block: payload.block, shape: shape, dashed: mark.dashed, sticker: mark.sticker()}, index
	}
	block := e.block
	if e.tool == toolBlur {
		block = e.blurStrength
		if block == 0 {
			block = blurStrengths[1]
		}
	}
	return markStyle{tool: e.tool, color: e.color, width: e.width, font: e.fontSize, corner: e.corner,
		block: block, shape: e.mosaic, dashed: e.dashed, sticker: e.sticker}, -1
}

func (s *session) applyStyle(item tbItem) {
	style, index := s.currentStyle()
	next := style
	switch item.action {
	case actColor:
		next.color = item.swatch
		if style.color.A != 0 {
			next.color.A = style.color.A
		}
	case actOpacity:
		next.color.A = uint8(round(item.size * 255 / 100))
	case actWidth:
		next.width = item.width
	case actFont:
		next.font = item.size
	case actMosaic:
		next.block = int(item.size)
	case actMosaicShape:
		next.shape = item.shape
	case actCorner:
		next.corner = item.size
	case actDash:
		next.dashed = !style.dashed
	case actSticker:
		next.sticker = item.sticker
	}
	if style == next {
		return
	}
	if style.color != next.color && style.tool.drawable() {
		s.colors[style.tool] = next.color
	}
	if index < 0 {
		s.sticker = next.sticker
		s.color, s.width, s.fontSize, s.corner, s.mosaic, s.dashed = next.color, next.width, next.font, next.corner, next.shape, next.dashed
		if s.tool == toolBlur {
			s.blurStrength = next.block
		} else {
			s.block = next.block
		}
		return
	}
	mark := s.annots.list[index]
	mark.color, mark.width, mark.dashed = next.color, next.width, next.dashed
	switch mark.tool {
	case toolText, toolWatermark:
		text := mark.text()
		text.size = next.font
		mark.data = text
	case toolRect:
		mark.data = cornerRadius(next.corner)
	case toolSticker:
		mark.data = next.sticker
	case toolMosaic, toolBlur:
		payload := mark.mosaic()
		payload.block = next.block
		mark.data = payload
	}
	s.annots.begin()
	s.annots.list[index] = mark
	if style.block != next.block {
		s.rebakeEffect(index)
	}
}
