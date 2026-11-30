package app

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/segmenter"
)

const (
	textEditorPadding = 4
	textBoxMinSide    = 2 * textEditorPadding
	textBoxInset      = 2
)

// A fitted layout can be shared by the overlay, export and undo snapshots.
type boxTextLayout struct {
	width, height float32
	lines         []boxTextLine
}

type boxTextLine struct {
	x      float32
	shaped *ui.TextLayout
}

func initialTextSize(bounds box) float32 {
	return numFont.spec().clampQuantize((min(bounds.W, bounds.H) - 2*textEditorPadding) / 1.35)
}

func (text textMark) laidOut(bounds box) textMark {
	if text.boxed {
		if text.size <= 0 {
			text.size = legacyBoxTextSize(text, bounds)
		}
		text.layout = layoutBoxText(text, bounds)
	}
	return text
}

// layoutBoxText flows text at its given size. The box sets the line width or
// direction, and the painted bounds grow if that size needs more room.
func layoutBoxText(text textMark, bounds box) *boxTextLayout {
	value := strings.ReplaceAll(text.value, "\r\n", "\n")
	area := bounds.inset(textBoxInset)
	if value == "" || area.empty() {
		return nil
	}
	font := ui.Font{Family: text.family, Size: text.size}
	if bounds.W >= bounds.H {
		shaped := ui.ShapeText(value, font, area.W)
		width, height := shaped.Size()
		return &boxTextLayout{width: width, height: height, lines: []boxTextLine{{shaped: shaped}}}
	}

	columns := verticalTextColumns(value)
	layout := &boxTextLayout{lines: make([]boxTextLine, 0, len(columns))}
	for _, column := range columns {
		shaped := ui.ShapeRichTextWith([]ui.Span{{Text: column}}, font, ui.TextShape{Align: ui.Center})
		width, height := shaped.Size()
		columnWidth := max(width, text.size)
		layout.lines = append(layout.lines, boxTextLine{x: -layout.width - (columnWidth+width)/2, shaped: shaped})
		layout.width += columnWidth
		layout.height = max(layout.height, height)
	}
	for i := range layout.lines {
		layout.lines[i].x += max(area.W, layout.width)
	}
	return layout
}

// Older text boxes stored their geometry and omitted Font. Recover a size
// once when opening such a project so it can use the same toolbar controls.
func legacyBoxTextSize(text textMark, bounds box) float32 {
	area := bounds.inset(textBoxInset)
	spec := numFont.spec()
	low, high := int(spec.min), max(int(spec.min), min(int(spec.max), int(min(area.W, area.H))))
	for low < high {
		size := low + (high-low+1)/2
		text.size = float32(size)
		layout := layoutBoxText(text, bounds)
		if layout == nil || layout.width <= area.W && layout.height <= area.H {
			low = size
		} else {
			high = size - 1
		}
	}
	return float32(low)
}

// A line becomes a column of whole graphemes. Explicit newlines start the
// next column to its left.
func verticalTextColumns(value string) []string {
	columns := strings.Split(value, "\n")
	var seg segmenter.Segmenter
	for i, column := range columns {
		seg.Init([]rune(column))
		it := seg.GraphemeIterator()
		var stacked strings.Builder
		stacked.Grow(len(column))
		for it.Next() {
			if stacked.Len() != 0 {
				stacked.WriteByte('\n')
			}
			for _, r := range it.Grapheme().Text {
				stacked.WriteRune(r)
			}
		}
		columns[i] = stacked.String()
	}
	return columns
}

func (layout *boxTextLayout) paint(p *ui.Painter, bounds box, ink, shadow ui.Color) {
	if layout == nil {
		return
	}
	inside := bounds.inset(textBoxInset)
	for _, line := range layout.lines {
		x, y := inside.X+line.x, inside.Y
		p.TextLayout(line.shaped, x+1, y+1, shadow)
		p.TextLayout(line.shaped, x, y, ink)
	}
}

func dragTextBox(s *session, a *annot, at pt) {
	a.to = pt{X: min(max(at.X, s.sel.X), s.sel.maxX()), Y: min(max(at.Y, s.sel.Y), s.sel.maxY())}
}
