package ocr

import (
	"image"
	"image/color"
	"math"
	"sort"
	"strings"

	"golang.org/x/image/draw"
)

// tableROI finds the tight bounding rectangle of the table grid inside a larger
// screenshot (e.g., when a user captures an Excel sheet along with toolbar/tabs
// or surrounding desktop padding). Coordinates are relative to (0, 0) of gray.
func locateTableROI(gray []uint8, w, h int) image.Rectangle {
	full := image.Rect(0, 0, w, h)
	if w < 80 || h < 48 {
		return full
	}

	// Scan horizontal and vertical edge runs with relaxed coverage (22%) to
	// locate the horizontal/vertical extent of gridlines.
	hHits := findLineSpans(gray, w, h, true)
	vHits := findLineSpans(gray, w, h, false)
	if len(hHits) < 2 {
		return full
	}

	// Collect horizontal extent from horizontal gridlines and vertical extent
	// from both horizontal lines and vertical lines inside that X span.
	minY, maxY := h, 0
	minX, maxX := w, 0
	for _, s := range hHits {
		if s.pos < minY {
			minY = s.pos
		}
		if s.pos > maxY {
			maxY = s.pos
		}
		if s.start < minX {
			minX = s.start
		}
		if s.end > maxX {
			maxX = s.end
		}
	}
	for _, s := range vHits {
		if s.pos >= minX-8 && s.pos <= maxX+8 {
			if s.pos < minX {
				minX = s.pos
			}
			if s.pos > maxX {
				maxX = s.pos
			}
			if s.start < minY {
				minY = s.start
			}
			if s.end > maxY {
				maxY = s.end
			}
		}
	}

	// Expand slightly (4px) to keep outer border pixels inside the ROI without
	// inflating ROI size and diluting line coverage ratios.
	const pad = 4
	minX = max(0, minX-pad)
	maxX = min(w, maxX+pad+1)
	minY = max(0, minY-pad)
	maxY = min(h, maxY+pad+1)

	roi := image.Rect(minX, minY, maxX, maxY)
	if roi.Dx() < 48 || roi.Dy() < 28 {
		return full
	}
	// Only narrow if the ROI meaningfully trims margins (saves wasted re-scan).
	if roi.Dx() >= w*9/10 && roi.Dy() >= h*9/10 {
		return full
	}
	return roi
}

type lineSpan struct {
	pos        int
	start, end int
}

// findLineSpans finds long uniform 1-2px ridge/valley runs along either axis,
// returning their start/end coordinates so partial-width tables inside a wider
// window screenshot can be localized accurately.
func findLineSpans(gray []uint8, w, h int, horizontal bool) []lineSpan {
	primary, secondary := h, w
	if !horizontal {
		primary, secondary = w, h
	}
	minRun := max(48, int(float64(secondary)*0.22))
	const minContrast = 8
	var spans []lineSpan
	for p := 1; p < primary-1; p++ {
		run := 0
		runStart := 0
		bestRun := 0
		bestStart, bestEnd := 0, 0
		for s := 0; s < secondary; s++ {
			var cur, prev, next int
			if horizontal {
				cur = int(gray[p*w+s])
				prev = int(gray[(p-1)*w+s])
				next = int(gray[(p+1)*w+s])
			} else {
				cur = int(gray[s*w+p])
				prev = int(gray[s*w+(p-1)])
				next = int(gray[s*w+(p+1)])
			}
			dPrev, dNext := cur-prev, cur-next
			isLine := (dPrev <= -minContrast && dNext <= -minContrast) ||
				(dPrev >= minContrast && dNext >= minContrast)
			if isLine {
				if run == 0 {
					runStart = s
				}
				run++
				if run > bestRun {
					bestRun = run
					bestStart = runStart
					bestEnd = s
				}
			} else {
				// Allow 1-2px crossings (e.g. perpendicular gridlines intersecting
				// at exact cell corners) to keep the span continuous.
				if run > 0 && s+1 < secondary {
					var nxt int
					if horizontal {
						nxt = int(gray[p*w+(s+1)])
					} else {
						nxt = int(gray[(s+1)*w+p])
					}
					if absInt(cur-nxt) <= 12 {
						run++
						if run > bestRun {
							bestRun = run
							bestStart = runStart
							bestEnd = s
						}
						continue
					}
				}
				run = 0
			}
		}
		if bestRun >= minRun {
			spans = append(spans, lineSpan{pos: p, start: bestStart, end: bestEnd})
			p += 3
		}
	}
	return spans
}

// eraseGridLines clones img and paints over detected 1-2px horizontal/vertical
// gridlines using each pixel's immediate off-line background neighbor. Removing
// crisp gridlines before running OCR prevents lines touching text from being
// misread as '|', '1', 'I', or '_' and avoids broken character strokes.
func eraseGridLines(img image.Image, g visualGrid) *image.RGBA {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), img, bounds.Min, draw.Src)

	// Erase horizontal gridlines (1-2px band).
	for _, y := range g.hLines {
		if y <= 2 || y >= h-3 {
			continue
		}
		for x := 0; x < w; x++ {
			if !g.isLinePixelAt(x, y, true) {
				continue
			}
			above := out.RGBAAt(x, y-2)
			below := out.RGBAAt(x, y+2)
			fill := blendColor(above, below)
			for dy := -1; dy <= 1; dy++ {
				py := y + dy
				if py <= 0 || py >= h-1 {
					continue
				}
				cur := out.RGBAAt(x, py)
				if colorDist(cur, fill) > 6 && colorDist(cur, fill) < 140 {
					// Preserve high-contrast dark text pixels that happen to cross the line.
					out.SetRGBA(x, py, fill)
				}
			}
		}
	}
	// Erase vertical gridlines (1-2px band).
	for _, x := range g.vLines {
		if x <= 2 || x >= w-3 {
			continue
		}
		for y := 0; y < h; y++ {
			if !g.isLinePixelAt(x, y, false) {
				continue
			}
			left := out.RGBAAt(x-2, y)
			right := out.RGBAAt(x+2, y)
			fill := blendColor(left, right)
			for dx := -1; dx <= 1; dx++ {
				px := x + dx
				if px <= 0 || px >= w-1 {
					continue
				}
				cur := out.RGBAAt(px, y)
				if colorDist(cur, fill) > 6 && colorDist(cur, fill) < 140 {
					out.SetRGBA(px, y, fill)
				}
			}
		}
	}
	return out
}

func blendColor(a, b color.RGBA) color.RGBA {
	return color.RGBA{
		R: uint8((int(a.R) + int(b.R)) / 2),
		G: uint8((int(a.G) + int(b.G)) / 2),
		B: uint8((int(a.B) + int(b.B)) / 2),
		A: 255,
	}
}

func colorDist(a, b color.RGBA) int {
	dr := int(a.R) - int(b.R)
	dg := int(a.G) - int(b.G)
	db := int(a.B) - int(b.B)
	if dr < 0 {
		dr = -dr
	}
	if dg < 0 {
		dg = -dg
	}
	if db < 0 {
		db = -db
	}
	return max(dr, max(dg, db))
}

// prepareTableOCRImage cleans gridlines and upscales small-row tables (e.g.
// 1x Excel screenshots with row height < 32px) so native OCR engines (macOS
// Vision & Windows.Media.Ocr) stop skipping tiny digits and short single-char
// cells. Normalized region coordinates remain identical to the original image.
func prepareTableOCRImage(img image.Image, g visualGrid) image.Image {
	cleaned := eraseGridLines(img, g)
	avgRowH := averageSpacing(g.hLines)
	w, h := cleaned.Bounds().Dx(), cleaned.Bounds().Dy()
	// Upscale 2x when row height is small and the result stays well under
	// Vision/WinOCR tile limits.
	if avgRowH > 0 && avgRowH < 34 && max(w, h) <= 1400 {
		dst := image.NewRGBA(image.Rect(0, 0, w*2, h*2))
		draw.CatmullRom.Scale(dst, dst.Bounds(), cleaned, cleaned.Bounds(), draw.Src, nil)
		return dst
	}
	return cleaned
}

func averageSpacing(coords []int) float64 {
	if len(coords) < 2 {
		return 0
	}
	gaps := make([]float64, 0, len(coords)-1)
	for i := 1; i < len(coords); i++ {
		if d := coords[i] - coords[i-1]; d > 0 {
			gaps = append(gaps, float64(d))
		}
	}
	return median(gaps)
}

// refineCellsByColumnStrips handles the #1 accuracy killer of system OCR on
// dense tables: adjacent cells on the same row getting merged or tiny single-
// digit cells getting skipped. When an explicit visual grid is present (Excel /
// Feishu) and some cells appear empty despite containing ink pixels OR lines
// crossed vertical borders, we pack those target cells into a clean, generous
// 2x-upscaled padded strip image and re-run a single fast OCR pass.
//
// Because all suspect cells are packed into ONE padded strip image (with clear
// horizontal separation and crisp 1-column layout), this costs only 1 extra OCR
// call regardless of how many cells needed refinement.
func refineSuspectCells(
	img image.Image,
	g visualGrid,
	st *StructuredTable,
	rOff, cOff int,
	ocrFunc func(image.Image) ([]Region, error),
) {
	if img == nil || st == nil || len(g.vLines) < 3 || len(g.hLines) < 3 || ocrFunc == nil {
		return
	}
	if rOff < 0 || cOff < 0 || rOff+st.Rows >= len(g.hLines) || cOff+st.Columns >= len(g.vLines) {
		return
	}
	// Map grid coordinates back to image.
	bounds := img.Bounds()
	// Identify suspect cells: cells currently empty in st that visually contain
	// non-background ink (common for tiny numbers like "0", "1", "8", "P0").
	occupied := make([][]bool, st.Rows)
	for r := range occupied {
		occupied[r] = make([]bool, st.Columns)
	}
	for _, c := range st.Cells {
		for dr := 0; dr < max(1, c.RowSpan); dr++ {
			for dc := 0; dc < max(1, c.ColumnSpan); dc++ {
				if c.Row+dr < st.Rows && c.Column+dc < st.Columns {
					occupied[c.Row+dr][c.Column+dc] = strings.TrimSpace(c.Text) != ""
				}
			}
		}
	}

	type cellPatch struct {
		row, col int
		rect     image.Rectangle
	}
	var suspects []cellPatch
	for r := 0; r < st.Rows; r++ {
		for c := 0; c < st.Columns; c++ {
			if occupied[r][c] {
				continue
			}
			// Inset 2px from gridlines to inspect only interior pixels.
			x0 := g.vLines[cOff+c] + 2
			y0 := g.hLines[rOff+r] + 2
			x1 := g.vLines[cOff+c+1] - 2
			y1 := g.hLines[rOff+r+1] - 2
			if x1-x0 < 6 || y1-y0 < 6 {
				continue
			}
			if cellHasTextInk(g.gray, g.width, g.height, x0, y0, x1, y1) {
				suspects = append(suspects, cellPatch{
					row: r, col: c,
					rect: image.Rect(bounds.Min.X+x0, bounds.Min.Y+y0, bounds.Min.X+x1, bounds.Min.Y+y1),
				})
			}
		}
	}
	if len(suspects) == 0 || len(suspects) > 48 {
		return
	}

	// Pack all suspect cell crops vertically into one clean 2x-upscaled strip
	// with generous white padding between slots so OCR treats each slot as an
	// isolated, high-resolution line.
	const scale = 2
	const padX, padY = 24, 18
	maxW := 0
	totalH := padY
	type slot struct {
		patch      cellPatch
		y0, y1     int
		dstW, dstH int
	}
	slots := make([]slot, 0, len(suspects))
	for _, p := range suspects {
		dw, dh := p.rect.Dx()*scale, p.rect.Dy()*scale
		if dw > maxW {
			maxW = dw
		}
		slots = append(slots, slot{patch: p, y0: totalH, y1: totalH + dh, dstW: dw, dstH: dh})
		totalH += dh + padY
	}
	stripW := maxW + padX*2
	if stripW < 64 || totalH < 32 || stripW*totalH > 8_000_000 {
		return
	}
	strip := image.NewRGBA(image.Rect(0, 0, stripW, totalH))
	draw.Draw(strip, strip.Bounds(), image.White, image.Point{}, draw.Src)
	for _, sl := range slots {
		dstRect := image.Rect(padX, sl.y0, padX+sl.dstW, sl.y1)
		draw.CatmullRom.Scale(strip, dstRect, img, sl.patch.rect, draw.Src, nil)
	}

	regions, err := ocrFunc(strip)
	if err != nil || len(regions) == 0 {
		return
	}

	// Map recognized text back to its slot by vertical center.
	slotTexts := make([][]string, len(slots))
	for _, reg := range regions {
		t := strings.TrimSpace(reg.Text)
		if t == "" {
			continue
		}
		cy := (float64(reg.Y) + float64(reg.Height)/2) * float64(totalH)
		for idx, sl := range slots {
			if cy >= float64(sl.y0)-float64(padY)/2 && cy <= float64(sl.y1)+float64(padY)/2 {
				slotTexts[idx] = append(slotTexts[idx], t)
				break
			}
		}
	}

	for idx, parts := range slotTexts {
		if len(parts) == 0 {
			continue
		}
		text := joinCellLines(parts)
		if text == "" {
			continue
		}
		sl := slots[idx]
		st.Cells = append(st.Cells, TableCell{
			Row:        sl.patch.row,
			Column:     sl.patch.col,
			RowSpan:    1,
			ColumnSpan: 1,
			Text:       text,
		})
	}
	sort.SliceStable(st.Cells, func(i, j int) bool {
		if st.Cells[i].Row != st.Cells[j].Row {
			return st.Cells[i].Row < st.Cells[j].Row
		}
		return st.Cells[i].Column < st.Cells[j].Column
	})
}

// cellHasTextInk checks whether a cell's interior contains enough high-contrast
// foreground pixels relative to its background mode to likely hold readable text
// (filtering out pure solid fills, tiny 2-3px cursor artifacts, or empty cells).
func cellHasTextInk(gray []uint8, w, h, x0, y0, x1, y1 int) bool {
	if x0 < 0 || y0 < 0 || x1 > w || y1 > h || x1 <= x0 || y1 <= y0 {
		return false
	}
	// Estimate background luminance from cell border ring.
	var border []int
	for x := x0; x < x1; x += max(1, (x1-x0)/8) {
		border = append(border, int(gray[y0*w+x]), int(gray[(y1-1)*w+x]))
	}
	if len(border) == 0 {
		return false
	}
	sort.Ints(border)
	bg := border[len(border)/2]

	ink := 0
	total := (x1 - x0) * (y1 - y0)
	for y := y0; y < y1; y++ {
		off := y * w
		for x := x0; x < x1; x++ {
			if absInt(int(gray[off+x])-bg) >= 35 {
				ink++
			}
		}
	}
	// Text typically occupies 1.5%..60% of a cell and at least 8 pixels.
	ratio := float64(ink) / float64(total)
	return ink >= 8 && ratio >= 0.012 && ratio <= 0.65
}

// isLikelyBadgeIcon filters tiny isolated symbol-only regions (e.g., Feishu
// sort arrows, web checkboxes, empty bullet icons) from polluting table cells.
func filterTableNoiseText(s string) string {
	s = strings.TrimSpace(s)
	switch s {
	case "▾", "▴", "▼", "▲", "▸", "◂", "⌄", "⌃", "☐", "☑", "✓", "✕", "⋮", "⋯", "⊕":
		return ""
	}
	return s
}

// detectColumnSpanTextSplits checks if any text line in a visual-grid table
// crosses multiple columns and estimates whether its bounding box genuinely
// carries multiple columns vs a single overflowing label.
func clamp01(v float64) float64 {
	return math.Max(0, math.Min(1, v))
}
