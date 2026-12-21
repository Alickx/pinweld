package app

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
	family              string
	block               int
	shape               mosaicShape
	dashed              bool
	sticker             stickerID
}

func (e *editor) selectedForTool() int {
	index := e.annots.selected()
	if index >= 0 && (e.tool == toolSelect || e.tool == toolText && e.annots.list[index].tool == toolText) {
		return index
	}
	return -1
}

func styleOfMark(mark annot) markStyle {
	payload := mark.mosaic()
	shape := mosaicBox
	if len(payload.points) != 0 {
		shape = mosaicBrush
	}
	text := mark.text()
	return markStyle{tool: mark.tool, color: mark.color, width: mark.width, font: text.size, family: text.family,
		corner: mark.radius(), block: payload.block, shape: shape, dashed: mark.dashed, sticker: mark.sticker()}
}

func (s *session) currentStyle() (markStyle, int) {
	if draft := s.editingText(); draft != nil {
		return styleOfMark(draft.mark), -1
	}
	return s.editor.currentStyle()
}

func (e *editor) currentStyle() (markStyle, int) {
	if index := e.selectedForTool(); index >= 0 {
		return styleOfMark(e.annots.list[index]), index
	}
	if e.tool == toolWatermark {
		wm := e.watermark.normalized()
		return markStyle{tool: toolWatermark, color: wm.Color, font: wm.Size, family: wm.Family}, -1
	}
	block := e.block
	if e.tool == toolBlur {
		block = e.blurStrength
		if block == 0 {
			block = defaultBlurStrength
		}
	}
	return markStyle{tool: e.tool, color: e.color, width: e.width, font: e.fontSize, family: e.textFamily, corner: e.corner,
		block: block, shape: e.mosaic, dashed: e.dashed, sticker: e.sticker}, -1
}

func applyStyleToMark(mark annot, next markStyle) annot {
	mark.color, mark.width, mark.dashed = next.color, next.width, next.dashed
	switch mark.tool {
	case toolText, toolWatermark:
		text := mark.text()
		if text.size != next.font || text.family != next.family {
			text.size, text.family = next.font, next.family
			mark.data = text.laidOut(boxBetween(mark.from, mark.to))
		}
	case toolRect:
		mark.data = cornerRadius(next.corner)
	case toolSticker:
		mark.data = next.sticker
	case toolMosaic, toolBlur:
		payload := mark.mosaic()
		payload.block = next.block
		mark.data = payload
	}
	return mark
}

func (s *session) setTextFont(family string) {
	style, index := s.currentStyle()
	if !style.tool.textTool() || style.family == family {
		return
	}
	style.family = family
	if draft := s.editingText(); draft != nil {
		draft.mark = applyStyleToMark(draft.mark, style)
		return
	}
	if index < 0 {
		if style.tool == toolWatermark {
			s.watermark.Family = family
			s.styles[toolWatermark].FontFamily = family
			if s.app != nil {
				s.app.rememberToolFontFamily(toolWatermark, family)
			}
			return
		}
		s.textFamily = family
		return
	}
	s.annots.begin()
	s.annots.list[index] = applyStyleToMark(s.annots.list[index], style)
}

// recordToolNumericMemory updates editor.styles and app.annotStyles for the single
// numeric field changed, keeping other fields and tools isolated.
func (s *session) recordToolNumericMemory(kind tool, field numericKind, value float32) {
	if !kind.drawable() {
		return
	}
	switch field {
	case numWidth:
		if hasStrokeWidth(kind) {
			s.styles[kind].Width = numWidth.spec().clampQuantize(value)
		}
	case numFont:
		if kind.textTool() {
			s.styles[kind].FontSize = numFont.spec().clampQuantize(value)
		}
	case numMosaic:
		if kind == toolMosaic {
			s.styles[kind].MosaicBlock = int(numMosaic.spec().clampQuantize(value))
		}
	case numBlur:
		if kind == toolBlur {
			s.styles[kind].BlurStrength = int(numBlur.spec().clampQuantize(value))
		}
	default:
		return
	}
	if s.app != nil {
		s.app.rememberToolNumeric(kind, field, value)
	}
}

// commitNumeric is the single commit entry point for all numeric toolbar changes
// (slider drag release, wheel scroll, inline text input, and direct act(tbItem) calls).
// It returns true when an asynchronous effect rebake (Gaussian blur) is now pending
// and will run afterAction upon completion.
func (s *session) commitNumeric(target numericTarget, base markStyle, startVal, nextVal float32, afterAction *tbItem) bool {
	spec := target.kind.spec()
	if spec.kind == numNone || target.draft != s.editingText() {
		return false
	}
	nextVal = spec.clampQuantize(nextVal)
	if nextVal == startVal {
		return false
	}
	next := spec.applyToStyle(base, nextVal)
	if base == next {
		return false
	}
	if draft := target.draft; draft != nil {
		draft.mark = applyStyleToMark(draft.mark, next)
		if target.kind == numFont {
			draft.manualSize = true
		}
		return false
	}

	// Updating creation default style (no selected annotation).
	if target.selectedIndex < 0 {
		if base.color != next.color && target.tool.drawable() {
			s.colors[target.tool] = next.color
		}
		if target.kind != numOpacity {
			s.recordToolNumericMemory(target.tool, target.kind, nextVal)
		}
		if target.kind == numFont && target.tool == toolText {
			s.manualTextSize = true
		}
		if target.tool == toolWatermark {
			s.watermark.Color = next.color
			s.watermark.Size = next.font
			s.color = next.color
			s.fontSize = next.font
			return false
		}
		s.color, s.width, s.fontSize, s.corner, s.mosaic, s.dashed = next.color, next.width, next.font, next.corner, next.shape, next.dashed
		if s.tool == toolBlur {
			s.blurStrength = next.block
		} else {
			s.block = next.block
		}
		return false
	}

	// Updating an existing selected annotation.
	index := target.selectedIndex
	if index < 0 || index >= len(s.annots.list) {
		return false
	}
	mark := applyStyleToMark(s.annots.list[index], next)

	// Selected Gaussian blur: run async rebake first and commit block + bitmap together
	// with a single undo step once completed.
	if mark.tool == toolBlur && target.kind == numBlur && base.block != next.block {
		s.startPendingNumericBlur(target, mark, nextVal, afterAction)
		return true
	}

	// Selected mosaic: bake once on commit, then replace atomically with 1 undo entry.
	if mark.tool == toolMosaic && target.kind == numMosaic && base.block != next.block {
		if !finishMosaic(s, &mark) {
			return false
		}
		s.recordToolNumericMemory(target.tool, target.kind, nextVal)
		s.annots.begin()
		s.annots.list[index] = mark
		return false
	}

	if base.color != next.color && target.tool.drawable() {
		s.colors[target.tool] = next.color
	}
	if target.kind != numOpacity {
		s.recordToolNumericMemory(target.tool, target.kind, nextVal)
	}
	s.annots.begin()
	s.annots.list[index] = mark
	return false
}

func (s *session) applyStyle(item tbItem) {
	style, index := s.currentStyle()
	if kind := item.numericKind(); kind != numNone {
		var val float32
		switch kind {
		case numWidth:
			val = item.width
		default:
			val = item.size
		}
		target := s.targetForNumeric(kind, style.tool, index)
		startVal := kind.spec().valueFromStyle(style)
		s.commitNumeric(target, style, startVal, val, nil)
		return
	}
	next := style
	switch item.action {
	case actColor:
		next.color = item.swatch
		if style.color.A != 0 {
			next.color.A = style.color.A
		}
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
	if draft := s.editingText(); draft != nil {
		draft.mark = applyStyleToMark(draft.mark, next)
		return
	}
	if style.color != next.color && style.tool.drawable() {
		s.colors[style.tool] = next.color
	}
	if index < 0 {
		if style.tool == toolWatermark {
			s.watermark.Color = next.color
			s.watermark.Size = next.font
			s.color = next.color
			s.fontSize = next.font
			return
		}
		s.sticker = next.sticker
		s.color, s.width, s.fontSize, s.corner, s.mosaic, s.dashed = next.color, next.width, next.font, next.corner, next.shape, next.dashed
		if s.tool == toolBlur {
			s.blurStrength = next.block
		} else {
			s.block = next.block
		}
		return
	}
	mark := applyStyleToMark(s.annots.list[index], next)
	s.annots.begin()
	s.annots.list[index] = mark
	if style.block != next.block {
		s.rebakeEffect(index)
	}
}
