package ocr

import (
	"image"
	"math"
	"sort"
	"strings"
)

// TableCell is a structured cell in a detected table, preserving row/column
// spans for merged cells (such as Excel merged headers or Lark/Feishu grouped
// tables).
type TableCell struct {
	Row, Column, RowSpan, ColumnSpan int
	Text                             string
}

// StructuredTable represents a table reconstructed from an image using visual
// grid/row cues and OCR text boxes.
type StructuredTable struct {
	Rows, Columns int
	Cells         []TableCell
	Style         TableStyle
	HasHeader     bool
	ExcelChrome   bool // true if Excel A/B/C column header and/or 1/2/3 row index chrome was detected
}

// TableStyle classifies the visual layout of a recognized table so downstream
// heuristics and UI hints can handle Excel, Lark/Feishu Bitable, and web admin
// tables cleanly.
type TableStyle int

const (
	TableStyleNone TableStyle = iota
	TableStyleExcel
	TableStyleFeishu
	TableStyleWeb
	TableStyleBorderless
)

func (s TableStyle) String() string {
	switch s {
	case TableStyleExcel:
		return "Excel"
	case TableStyleFeishu:
		return "飞书多维表"
	case TableStyleWeb:
		return "网页表格"
	case TableStyleBorderless:
		return "无边框表格"
	default:
		return ""
	}
}

// Grid returns a plain Rows×Columns string matrix for TSV/plain-text use.
// Merged cells place their text in the top-left anchor cell.
func (t StructuredTable) Grid() [][]string {
	if t.Rows <= 0 || t.Columns <= 0 {
		return nil
	}
	grid := make([][]string, t.Rows)
	for r := range grid {
		grid[r] = make([]string, t.Columns)
	}
	for _, cell := range t.Cells {
		if cell.Row >= 0 && cell.Row < t.Rows && cell.Column >= 0 && cell.Column < t.Columns {
			grid[cell.Row][cell.Column] = cell.Text
		}
	}
	return grid
}

// TSV returns tab-separated rows with empty trailing tabs trimmed per row.
func (t StructuredTable) TSV() string {
	grid := t.Grid()
	if len(grid) == 0 {
		return ""
	}
	out := make([]string, 0, len(grid))
	for _, row := range grid {
		out = append(out, strings.TrimRight(strings.Join(row, "\t"), "\t"))
	}
	return strings.Join(out, "\n")
}

// StripExcelChrome returns a copy of the table with Excel's A/B/C column header
// row and/or 1/2/3 row-number column removed when detected.
func (t StructuredTable) StripExcelChrome() StructuredTable {
	if !t.ExcelChrome || t.Rows <= 1 || t.Columns <= 1 {
		return t
	}
	grid := t.Grid()
	dropRow := isExcelColHeaderRow(grid[0])
	dropCol := isExcelRowIndexCol(grid, dropRow)
	if !dropRow && !dropCol {
		return t
	}
	rowOff, colOff := 0, 0
	if dropRow {
		rowOff = 1
	}
	if dropCol {
		colOff = 1
	}
	if t.Rows-rowOff <= 0 || t.Columns-colOff <= 0 {
		return t
	}
	out := StructuredTable{
		Rows:        t.Rows - rowOff,
		Columns:     t.Columns - colOff,
		Style:       t.Style,
		HasHeader:   t.HasHeader,
		ExcelChrome: false,
	}
	for _, cell := range t.Cells {
		r, c := cell.Row-rowOff, cell.Column-colOff
		if r < 0 || c < 0 {
			continue
		}
		rs, cs := cell.RowSpan, cell.ColumnSpan
		if r+rs > out.Rows {
			rs = out.Rows - r
		}
		if c+cs > out.Columns {
			cs = out.Columns - c
		}
		if rs <= 0 || cs <= 0 {
			continue
		}
		out.Cells = append(out.Cells, TableCell{
			Row:        r,
			Column:     c,
			RowSpan:    rs,
			ColumnSpan: cs,
			Text:       cell.Text,
		})
	}
	return out
}

// visualGrid describes horizontal/vertical boundaries detected directly from
// screenshot pixels (gridlines, zebra-striped row bands, web horizontal rules).
type visualGrid struct {
	width, height int
	// hLines and vLines are sorted pixel coordinates relative to image Min.
	hLines, vLines []int
	// gray stores 8-bit luminance (width*height) for checking internal segments
	// when detecting merged cells.
	gray  []uint8
	style TableStyle
}

// detectVisualGrid inspects img for gridlines and alternating row bands that
// characterize Excel, Feishu/Lark Bitable, and web admin tables. Pure Go, works
// identically on macOS, Windows, and Linux.
func detectVisualGrid(img image.Image) (visualGrid, bool) {
	if img == nil {
		return visualGrid{}, false
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w < 48 || h < 28 || w*h > 36_000_000 {
		return visualGrid{}, false
	}

	gray := imageToGray(img)

	// First try full-image scan; if full-image yields a weak/missing grid and
	// a table occupies only part of the screenshot (e.g. captured with window
	// chrome or margins), narrow to the table ROI and rescan.
	hRaw := detectAxisLines(gray, w, h, true)
	vRaw := detectAxisLines(gray, w, h, false)
	bandRows := detectHorizontalBandEdges(gray, w, h)
	if len(hRaw) < 3 || len(vRaw) < 3 {
		if roi := locateTableROI(gray, w, h); roi != image.Rect(0, 0, w, h) {
			rw, rh := roi.Dx(), roi.Dy()
			subGray := make([]uint8, rw*rh)
			for y := 0; y < rh; y++ {
				copy(subGray[y*rw:(y+1)*rw], gray[(roi.Min.Y+y)*w+roi.Min.X:(roi.Min.Y+y)*w+roi.Max.X])
			}
			hSub := offsetCoords(detectAxisLines(subGray, rw, rh, true), roi.Min.Y)
			vSub := offsetCoords(detectAxisLines(subGray, rw, rh, false), roi.Min.X)
			bSub := offsetCoords(detectHorizontalBandEdges(subGray, rw, rh), roi.Min.Y)
			if len(hSub) > len(hRaw) {
				hRaw = hSub
			}
			if len(vSub) > len(vRaw) {
				vRaw = vSub
			}
			if len(bSub) > len(bandRows) {
				bandRows = bSub
			}
		}
	}

	hMerged := mergeCoordSets(hRaw, bandRows, max(3, h/200))

	// Prune spurious very-tight lines (e.g. text underline or double-border noise).
	hLines := filterMinSpacing(hMerged, 12)
	vLines := filterMinSpacing(vRaw, 18)

	// Ensure outer borders exist if interior lines clearly define a grid.
	if len(hLines) >= 2 {
		hLines = ensureOuterBounds(hLines, h, 8)
	}
	if len(vLines) >= 2 {
		vLines = ensureOuterBounds(vLines, w, 8)
	}

	hasH := len(hLines) >= 3 // at least 2 rows
	hasV := len(vLines) >= 3 // at least 2 columns

	if !hasH {
		return visualGrid{}, false
	}

	style := TableStyleWeb
	if hasV {
		if len(bandRows) >= 2 && hasHeaderShading(gray, w, h, hLines) {
			style = TableStyleFeishu
		} else {
			style = TableStyleExcel
		}
	}

	return visualGrid{
		width:  w,
		height: h,
		hLines: hLines,
		vLines: vLines,
		gray:   gray,
		style:  style,
	}, true
}

func offsetCoords(coords []int, delta int) []int {
	if delta == 0 || len(coords) == 0 {
		return coords
	}
	out := make([]int, len(coords))
	for i, v := range coords {
		out[i] = v + delta
	}
	return out
}

func imageToGray(img image.Image) []uint8 {
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	gray := make([]uint8, w*h)
	if rgba, ok := img.(*image.RGBA); ok {
		for y := 0; y < h; y++ {
			srcRow := (y+bounds.Min.Y-rgba.Rect.Min.Y)*rgba.Stride + (bounds.Min.X-rgba.Rect.Min.X)*4
			dstRow := y * w
			for x := 0; x < w; x++ {
				off := srcRow + x*4
				r, g, b := uint32(rgba.Pix[off]), uint32(rgba.Pix[off+1]), uint32(rgba.Pix[off+2])
				gray[dstRow+x] = uint8((299*r + 587*g + 114*b + 500) / 1000)
			}
		}
		return gray
	}
	for y := 0; y < h; y++ {
		dstRow := y * w
		for x := 0; x < w; x++ {
			r, g, b, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			gray[dstRow+x] = uint8((299*(r>>8) + 587*(g>>8) + 114*(b>>8) + 500) / 1000)
		}
	}
	return gray
}

// detectAxisLines finds crisp 1-2px horizontal (horizontal=true) or vertical
// (horizontal=false) lines by scanning for uniform-intensity runs that contrast
// with their immediate perpendicular neighbors (background).
func detectAxisLines(gray []uint8, w, h int, horizontal bool) []int {
	primary, secondary := h, w
	if !horizontal {
		primary, secondary = w, h
	}
	if primary < 8 || secondary < 24 {
		return nil
	}

	// Minimum coverage ratio of pixels along a line that look like border pixels.
	// Vertical lines in Feishu/Excel may be interrupted by merged header rows, so
	// 0.30 catches partial vertical gridlines while rejecting text strokes.
	minCoverage := 0.38
	if !horizontal {
		minCoverage = 0.30
	}
	// Minimum continuous run length to avoid counting scattered characters.
	minRun := max(20, int(float64(secondary)*0.18))
	// Contrast threshold: Excel's #D4D4D4 on #FFFFFF is delta=43; subtle web
	// borders (#EBEBEB on #FFFFFF) are delta=20; dark mode (#2D2D2D on #1E1E1E)
	// is delta=15. Using 8 catches all of them while smooth gradients don't form
	// thin 1-2px ridges.
	const minContrast = 8

	scores := make([]float64, primary)
	for p := 1; p < primary-1; p++ {
		edgeCount := 0
		run := 0
		bestRun := 0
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
			// Also check 2px out in case the border is 2px thick (Retina 2x).
			var prev2, next2 int
			if p >= 2 && p+2 < primary {
				if horizontal {
					prev2 = int(gray[(p-2)*w+s])
					next2 = int(gray[(p+2)*w+s])
				} else {
					prev2 = int(gray[s*w+(p-2)])
					next2 = int(gray[s*w+(p+2)])
				}
			} else {
				prev2, next2 = prev, next
			}

			// A line pixel is either a thin ridge/valley (both sides similar
			// and contrasting with cur), or one side of a 2px line.
			isLine := false
			dPrev, dNext := cur-prev, cur-next
			dPrev2, dNext2 := cur-prev2, cur-next2
			if (dPrev <= -minContrast && dNext <= -minContrast) ||
				(dPrev >= minContrast && dNext >= minContrast) {
				isLine = true
			} else if absInt(cur-next) <= 3 && ((dPrev <= -minContrast && dNext2 <= -minContrast) || (dPrev >= minContrast && dNext2 >= minContrast)) {
				isLine = true
			} else if absInt(cur-prev) <= 3 && ((dPrev2 <= -minContrast && dNext <= -minContrast) || (dPrev2 >= minContrast && dNext >= minContrast)) {
				isLine = true
			}

			if isLine {
				// Confirm uniformity along the line direction so random text
				// edges don't form a fake run.
				if s > 0 {
					var prevAlong int
					if horizontal {
						prevAlong = int(gray[p*w+(s-1)])
					} else {
						prevAlong = int(gray[(s-1)*w+p])
					}
					if absInt(cur-prevAlong) <= 12 {
						run++
					} else {
						run = 1
					}
				} else {
					run = 1
				}
				if run > bestRun {
					bestRun = run
				}
				edgeCount++
			} else {
				run = 0
			}
		}
		cov := float64(edgeCount) / float64(secondary)
		if cov >= minCoverage && bestRun >= minRun {
			scores[p] = cov
		}
	}

	// Non-maximum suppression: collapse adjacent 1..4px line bands into one peak.
	var lines []int
	for p := 1; p < primary-1; p++ {
		if scores[p] == 0 {
			continue
		}
		bestPos, bestScore := p, scores[p]
		for q := p + 1; q < primary-1 && q <= p+4; q++ {
			if scores[q] > bestScore {
				bestPos, bestScore = q, scores[q]
			}
			if scores[q] > 0 {
				p = q
			}
		}
		lines = append(lines, bestPos)
	}
	return lines
}

// detectHorizontalBandEdges finds row boundaries in borderless zebra-striped
// tables and shaded web table headers by taking each scanline's background
// (mode/median brightness) and locating sharp step transitions.
func detectHorizontalBandEdges(gray []uint8, w, h int) []int {
	if w < 48 || h < 28 {
		return nil
	}
	bg := make([]int, h)
	// Sample up to 64 evenly spaced columns to estimate each row's background
	// color (75th-percentile / median-like robust against text).
	step := max(1, w/64)
	samples := make([]int, 0, 68)
	for y := 0; y < h; y++ {
		samples = samples[:0]
		rowOff := y * w
		for x := 0; x < w; x += step {
			samples = append(samples, int(gray[rowOff+x]))
		}
		sort.Ints(samples)
		// Median background luminance of this horizontal scanline.
		bg[y] = samples[len(samples)/2]
	}

	var edges []int
	for y := 2; y < h-2; y++ {
		above := (bg[y-2] + bg[y-1]) / 2
		below := (bg[y+1] + bg[y+2]) / 2
		if absInt(above-below) >= 5 && absInt(bg[y-2]-bg[y-1]) <= 2 && absInt(bg[y+1]-bg[y+2]) <= 2 {
			// Verify the color step persists across at least 55% of columns.
			match := 0
			total := 0
			for x := 0; x < w; x += step {
				total++
				a := int(gray[(y-2)*w+x])
				b := int(gray[(y+2)*w+x])
				if absInt(a-above) <= 6 && absInt(b-below) <= 6 {
					match++
				}
			}
			if total > 0 && float64(match)/float64(total) >= 0.55 {
				edges = append(edges, y)
				y += 4
			}
		}
	}
	return edges
}

func hasHeaderShading(gray []uint8, w, h int, hLines []int) bool {
	if len(hLines) < 3 {
		return false
	}
	y1 := (hLines[0] + hLines[1]) / 2
	y2 := (hLines[1] + hLines[2]) / 2
	if y1 < 0 || y1 >= h || y2 < 0 || y2 >= h {
		return false
	}
	b1 := rowBackground(gray, w, y1)
	b2 := rowBackground(gray, w, y2)
	return absInt(b1-b2) >= 5
}

func rowBackground(gray []uint8, w, y int) int {
	step := max(1, w/64)
	samples := make([]int, 0, 68)
	off := y * w
	for x := 0; x < w; x += step {
		samples = append(samples, int(gray[off+x]))
	}
	sort.Ints(samples)
	return samples[len(samples)/2]
}

func mergeCoordSets(a, b []int, tol int) []int {
	if len(a) == 0 {
		return append([]int(nil), b...)
	}
	if len(b) == 0 {
		return append([]int(nil), a...)
	}
	all := make([]int, 0, len(a)+len(b))
	all = append(all, a...)
	all = append(all, b...)
	sort.Ints(all)
	out := all[:0]
	for _, v := range all {
		if len(out) == 0 || v-out[len(out)-1] > tol {
			out = append(out, v)
		}
	}
	return out
}

func filterMinSpacing(coords []int, minGap int) []int {
	if len(coords) <= 1 {
		return coords
	}
	out := make([]int, 0, len(coords))
	for _, c := range coords {
		if len(out) == 0 || c-out[len(out)-1] >= minGap {
			out = append(out, c)
		}
	}
	return out
}

func ensureOuterBounds(coords []int, limit, margin int) []int {
	if len(coords) == 0 {
		return coords
	}
	out := make([]int, 0, len(coords)+2)
	if coords[0] > margin {
		out = append(out, 0)
	}
	out = append(out, coords...)
	if limit-1-coords[len(coords)-1] > margin {
		out = append(out, limit-1)
	}
	return out
}

// hasSegment checks whether a grid boundary line actually exists between two
// adjacent cells in the image; missing interior segments indicate merged cells.
func (g visualGrid) hasVerticalSegment(x, y0, y1 int) bool {
	if x <= 1 || x >= g.width-2 || y1-y0 < 6 {
		return true
	}
	margin := min(3, (y1-y0)/4)
	start, end := y0+margin, y1-margin
	if end <= start {
		return true
	}
	hits := 0
	total := end - start
	for y := start; y < end; y++ {
		if g.isLinePixelAt(x, y, false) {
			hits++
		}
	}
	return float64(hits)/float64(total) >= 0.45
}

func (g visualGrid) hasHorizontalSegment(y, x0, x1 int) bool {
	if y <= 1 || y >= g.height-2 || x1-x0 < 6 {
		return true
	}
	margin := min(3, (x1-x0)/4)
	start, end := x0+margin, x1-margin
	if end <= start {
		return true
	}
	hits := 0
	total := end - start
	for x := start; x < end; x++ {
		if g.isLinePixelAt(x, y, true) {
			hits++
		}
	}
	return float64(hits)/float64(total) >= 0.45
}

func (g visualGrid) isLinePixelAt(x, y int, horizontal bool) bool {
	const minContrast = 7
	// Check small window +-1px around detected axis coordinate for subpixel/2x lines.
	for d := -1; d <= 1; d++ {
		px, py := x, y
		if horizontal {
			py += d
		} else {
			px += d
		}
		if px < 2 || px >= g.width-2 || py < 2 || py >= g.height-2 {
			continue
		}
		cur := int(g.gray[py*g.width+px])
		var a, b, a2, b2 int
		if horizontal {
			a = int(g.gray[(py-1)*g.width+px])
			b = int(g.gray[(py+1)*g.width+px])
			a2 = int(g.gray[(py-2)*g.width+px])
			b2 = int(g.gray[(py+2)*g.width+px])
		} else {
			a = int(g.gray[py*g.width+(px-1)])
			b = int(g.gray[py*g.width+(px+1)])
			a2 = int(g.gray[py*g.width+(px-2)])
			b2 = int(g.gray[py*g.width+(px+2)])
		}
		// Thin line or step-edge (for zebra bands).
		if absInt(cur-a) >= minContrast || absInt(cur-b) >= minContrast || absInt(a2-b2) >= minContrast {
			return true
		}
	}
	return false
}

// buildTableWithImage combines OCR text regions with pixel-level visual table
// cues (gridlines, zebra bands, merged-cell boundaries) and falls back to an
// enhanced projection-based layout analyzer for borderless tables.
func buildTableWithImage(img image.Image, regions []Region) (string, [][]string, *StructuredTable) {
	lines := regionsToLines(regions)
	lines = withoutBlanks(lines)
	if len(lines) == 0 {
		return "", nil, nil
	}

	// Try visual grid detection when we have the source image.
	if img != nil {
		if grid, ok := detectVisualGrid(img); ok {
			if st, ok := reconstructFromGrid(grid, lines); ok {
				return st.TSV(), st.Grid(), &st
			}
		}
	}

	// Fallback: improved coordinate-based table reconstruction (handles
	// borderless tables, multi-line wrapped cells, and wide headers better).
	text, rows, st := arrangeLinesEnhanced(lines)
	return text, rows, st
}

func regionsToLines(regions []Region) []line {
	lines := make([]line, 0, len(regions))
	for _, r := range regions {
		text := filterTableNoiseText(r.Text)
		if text == "" {
			continue
		}
		lines = append(lines, line{
			text: text,
			x:    float64(r.X),
			y:    1 - float64(r.Y+r.Height),
			w:    float64(r.Width),
			h:    float64(r.Height),
		})
	}
	return lines
}

// reconstructFromGrid maps OCR text boxes onto detected visual row/column
// intervals, splitting lines that cross vertical gridlines, merging wrapped
// lines inside the same cell, and recovering merged cell spans.
func reconstructFromGrid(g visualGrid, lines []line) (StructuredTable, bool) {
	st, _, _, ok := reconstructFromGridWithOffsets(g, lines)
	return st, ok
}

func reconstructFromGridWithOffsets(g visualGrid, lines []line) (StructuredTable, int, int, bool) {
	if len(g.hLines) < 3 {
		return StructuredTable{}, 0, 0, false
	}

	// Convert normalized lines (Vision bottom-up y) into top-down pixel boxes.
	type pxLine struct {
		text       string
		x0, y0     float64
		x1, y1     float64
		cx, cy     float64
		origWeight float64
	}
	pxLines := make([]pxLine, 0, len(lines))
	for _, l := range lines {
		x0 := l.x * float64(g.width)
		x1 := (l.x + l.w) * float64(g.width)
		y0 := (1 - (l.y + l.h)) * float64(g.height)
		y1 := (1 - l.y) * float64(g.height)
		pxLines = append(pxLines, pxLine{
			text: l.text,
			x0:   x0, y0: y0, x1: x1, y1: y1,
			cx: (x0 + x1) / 2, cy: (y0 + y1) / 2,
		})
	}

	// Determine column boundaries: use detected vertical gridlines if present,
	// otherwise infer columns from text projection across the detected rows
	// (classic web admin table: horizontal row dividers, no vertical lines).
	vLines := g.vLines
	hasExplicitCols := len(vLines) >= 3
	if !hasExplicitCols {
		inferred := inferColumnBoundariesFromText(lines, g.width)
		if len(inferred) < 3 {
			return StructuredTable{}, 0, 0, false
		}
		vLines = inferred
	}

	// Trim empty leading/trailing rows/columns that have no text at all
	// (e.g. outer padding captured around a table).
	numRows := len(g.hLines) - 1
	numCols := len(vLines) - 1
	if numRows < 2 || numCols < 2 || numRows > 10000 || numCols > 256 {
		return StructuredTable{}, 0, 0, false
	}

	// Assign text boxes to grid cells. If a text box crosses an internal
	// vertical gridline that actually exists on that row, split its tokens
	// proportionally across the spanned columns so adjacent Excel/Feishu cells
	// merged by OCR are separated cleanly.
	cellLines := make([][][]pxLine, numRows)
	for r := range cellLines {
		cellLines[r] = make([][]pxLine, numCols)
	}

	insideCount := 0
	for _, pl := range pxLines {
		r := findInterval(g.hLines, pl.cy)
		if r < 0 {
			continue
		}
		insideCount++
		cStart := findInterval(vLines, pl.x0+2)
		cEnd := findInterval(vLines, pl.x1-2)
		if cStart < 0 {
			cStart = findInterval(vLines, pl.cx)
		}
		if cEnd < 0 {
			cEnd = cStart
		}
		if cStart < 0 {
			continue
		}
		if cEnd > cStart && hasExplicitCols {
			// Check whether real vertical borders separate cStart..cEnd on row r.
			splitCols := []int{cStart}
			for c := cStart; c < cEnd; c++ {
				if g.hasVerticalSegment(vLines[c+1], g.hLines[r], g.hLines[r+1]) {
					splitCols = append(splitCols, c+1)
				}
			}
			if len(splitCols) > 1 {
				// Split text across the crossed columns by proportional X positions.
				pieces := splitTextAcrossColumns(pl.text, pl.x0, pl.x1, vLines, splitCols)
				for idx, col := range splitCols {
					if idx < len(pieces) && strings.TrimSpace(pieces[idx]) != "" {
						piece := pl
						piece.text = strings.TrimSpace(pieces[idx])
						cellLines[r][col] = append(cellLines[r][col], piece)
					}
				}
				continue
			}
		}
		// Place in the column with maximum horizontal overlap (or start col for merged cell).
		targetCol := cStart
		if cEnd > cStart && !hasExplicitCols {
			bestOverlap := -1.0
			for c := cStart; c <= cEnd; c++ {
				ov := math.Min(pl.x1, float64(vLines[c+1])) - math.Max(pl.x0, float64(vLines[c]))
				if ov > bestOverlap {
					bestOverlap = ov
					targetCol = c
				}
			}
		}
		cellLines[r][targetCol] = append(cellLines[r][targetCol], pl)
	}

	// Ensure a reasonable share of OCR lines landed inside the grid.
	if insideCount == 0 || float64(insideCount)/float64(len(pxLines)) < 0.55 {
		return StructuredTable{}, 0, 0, false
	}

	// Assemble text per cell (merging multi-line wrapped content inside one cell).
	rawGrid := make([][]string, numRows)
	for r := 0; r < numRows; r++ {
		rawGrid[r] = make([]string, numCols)
		for c := 0; c < numCols; c++ {
			items := cellLines[r][c]
			if len(items) == 0 {
				continue
			}
			sort.SliceStable(items, func(i, j int) bool {
				// Group items on the same visual line by Y, then X.
				hMin := math.Min(items[i].y1-items[i].y0, items[j].y1-items[j].y0)
				if math.Abs(items[i].cy-items[j].cy) > hMin*0.55 {
					return items[i].cy < items[j].cy
				}
				return items[i].x0 < items[j].x0
			})
			parts := make([]string, 0, len(items))
			for _, it := range items {
				if t := strings.TrimSpace(it.text); t != "" {
					parts = append(parts, t)
				}
			}
			rawGrid[r][c] = joinCellLines(parts)
		}
	}

	// Trim completely empty outer rows/columns caused by screenshot margins.
	rMin, rMax := 0, numRows-1
	for rMin <= rMax && rowEmpty(rawGrid[rMin]) {
		rMin++
	}
	for rMax >= rMin && rowEmpty(rawGrid[rMax]) {
		rMax--
	}
	cMin, cMax := 0, numCols-1
	for cMin <= cMax && colEmpty(rawGrid, rMin, rMax, cMin) {
		cMin++
	}
	for cMax >= cMin && colEmpty(rawGrid, rMin, rMax, cMax) {
		cMax--
	}
	finalRows := rMax - rMin + 1
	finalCols := cMax - cMin + 1
	if finalRows < 2 || finalCols < 2 {
		return StructuredTable{}, 0, 0, false
	}

	// Check at least 2 rows have content in >= 2 columns (or merged header + >= 2 cols).
	multiColRows := 0
	for r := rMin; r <= rMax; r++ {
		nonEmpty := 0
		for c := cMin; c <= cMax; c++ {
			if rawGrid[r][c] != "" {
				nonEmpty++
			}
		}
		if nonEmpty >= 2 {
			multiColRows++
		}
	}
	if multiColRows < 2 {
		return StructuredTable{}, 0, 0, false
	}

	// Detect merged cells (RowSpan / ColumnSpan) when explicit borders exist.
	// Note: centered text in a horizontally merged header (e.g. Excel title
	// centered across cols 0..2) often lands in a middle column (col 1) while
	// cols 0 and 2 are empty and lack internal vertical borders. We therefore
	// compute connected merged regions purely from missing internal borders
	// first, and aggregate any text inside each merged rectangle onto its
	// top-left anchor cell.
	visited := make([][]bool, finalRows)
	for r := range visited {
		visited[r] = make([]bool, finalCols)
	}
	var cells []TableCell
	for r := 0; r < finalRows; r++ {
		for c := 0; c < finalCols; c++ {
			if visited[r][c] {
				continue
			}
			rowSpan, colSpan := 1, 1
			if hasExplicitCols {
				// Expand horizontally across missing vertical borders.
				for c+colSpan < finalCols && !visited[r][c+colSpan] &&
					!g.hasVerticalSegment(vLines[cMin+c+colSpan], g.hLines[rMin+r], g.hLines[rMin+r+1]) {
					colSpan++
				}
				// Expand vertically across missing horizontal borders when every
				// spanned column below also lacks the separating horizontal line.
				for r+rowSpan < finalRows {
					canMerge := true
					for cc := c; cc < c+colSpan; cc++ {
						if visited[r+rowSpan][cc] ||
							g.hasHorizontalSegment(g.hLines[rMin+r+rowSpan], vLines[cMin+cc], vLines[cMin+cc+1]) {
							canMerge = false
							break
						}
					}
					if !canMerge {
						break
					}
					rowSpan++
				}
			}
			var parts []string
			for dr := 0; dr < rowSpan; dr++ {
				for dc := 0; dc < colSpan; dc++ {
					visited[r+dr][c+dc] = true
					if t := rawGrid[rMin+r+dr][cMin+c+dc]; t != "" {
						parts = append(parts, t)
					}
				}
			}
			text := joinCellLines(parts)
			if text != "" || rowSpan > 1 || colSpan > 1 {
				cells = append(cells, TableCell{
					Row:        r,
					Column:     c,
					RowSpan:    rowSpan,
					ColumnSpan: colSpan,
					Text:       text,
				})
			}
		}
	}

	style := g.style
	if !hasExplicitCols {
		style = TableStyleWeb
	}

	st := StructuredTable{
		Rows:      finalRows,
		Columns:   finalCols,
		Cells:     cells,
		Style:     style,
		HasHeader: hasHeaderShading(g.gray, g.width, g.height, g.hLines[rMin:rMax+2]),
	}
	trimmedGrid := st.Grid()
	if isExcelColHeaderRow(trimmedGrid[0]) || isExcelRowIndexCol(trimmedGrid, false) {
		st.ExcelChrome = true
		st.Style = TableStyleExcel
	} else if looksLikeFeishuTable(trimmedGrid, st.HasHeader, hasExplicitCols) {
		st.Style = TableStyleFeishu
	}
	return st, rMin, cMin, true
}

// inferColumnBoundariesFromText projects text boxes onto the X axis (building a
// coverage histogram) and places column separators in the whitespace valleys.
// Unlike union-based merging, a single wide title or long cell does not glue
// two columns together.
func inferColumnBoundariesFromText(lines []line, width int) []int {
	if len(lines) < 4 || width < 48 {
		return nil
	}
	rows := rowsOf(lines)
	wideRows := 0
	for _, r := range rows {
		if len(r) >= 2 {
			wideRows++
		}
	}
	if wideRows < 2 {
		return nil
	}

	// Build a 1D occupancy histogram at 1px resolution using only multi-item rows
	// (so full-width titles don't fill every valley).
	occ := make([]int, width)
	for _, r := range rows {
		if len(r) < 2 {
			continue
		}
		for _, l := range r {
			x0 := clampInt(int(math.Floor(l.x*float64(width))), 0, width-1)
			x1 := clampInt(int(math.Ceil(l.right()*float64(width))), x0+1, width)
			for x := x0; x < x1; x++ {
				occ[x]++
			}
		}
	}

	// Find column valleys: runs where occupancy is 0 (or <= 10% of wideRows for
	// rare wide-text spillover), wide enough to separate columns.
	minValley := max(6, int(medianCharWidth(lines)*float64(width)*0.7))
	lowThresh := max(0, wideRows/8)
	var cuts []int
	inValley := false
	vStart := 0
	seenContent := false
	for x := 0; x < width; x++ {
		if occ[x] > lowThresh {
			if inValley && seenContent && x-vStart >= minValley {
				cuts = append(cuts, (vStart+x)/2)
			}
			inValley = false
			seenContent = true
		} else {
			if !inValley {
				inValley = true
				vStart = x
			}
		}
	}
	if len(cuts) == 0 {
		return nil
	}
	vLines := make([]int, 0, len(cuts)+2)
	vLines = append(vLines, 0)
	vLines = append(vLines, cuts...)
	vLines = append(vLines, width-1)
	return vLines
}

// splitTextAcrossColumns splits an OCR string whose bounding box spans multiple
// explicit grid columns into per-column segments using whitespace boundaries
// nearest to each vertical gridline's proportional position in the string.
func splitTextAcrossColumns(text string, x0, x1 float64, vLines []int, cols []int) []string {
	text = strings.TrimSpace(text)
	if len(cols) <= 1 || text == "" || x1 <= x0 {
		return []string{text}
	}
	// If the string has explicit whitespace tokens, assign each token to the
	// column whose center range contains the token's estimated X midpoint.
	fields := strings.Fields(text)
	if len(fields) >= len(cols) {
		out := make([]string, len(cols))
		totalWeight := 0.0
		weights := make([]float64, len(fields))
		for i, f := range fields {
			w := visualRuneWidth(f)
			weights[i] = w
			totalWeight += w
		}
		// Include single-space gaps between tokens in proportional layout.
		totalWeight += float64(len(fields)-1) * 0.6
		cursor := 0.0
		for i, f := range fields {
			midRatio := (cursor + weights[i]/2) / totalWeight
			px := x0 + midRatio*(x1-x0)
			// Find which of cols owns px.
			bestIdx := 0
			bestDist := math.MaxFloat64
			for ci, col := range cols {
				lo, hi := float64(vLines[col]), float64(vLines[col+1])
				if px >= lo && px <= hi {
					bestIdx = ci
					break
				}
				mid := (lo + hi) / 2
				if d := math.Abs(px - mid); d < bestDist {
					bestDist = d
					bestIdx = ci
				}
			}
			if out[bestIdx] != "" {
				out[bestIdx] += " "
			}
			out[bestIdx] += f
			cursor += weights[i] + 0.6
		}
		return out
	}

	// No spaces (e.g. CJK characters packed across tight gridlines): slice runes
	// proportionally by column boundaries.
	runes := []rune(text)
	if len(runes) < len(cols) {
		out := make([]string, len(cols))
		out[0] = text
		return out
	}
	out := make([]string, len(cols))
	totalW := visualRuneWidth(text)
	if totalW <= 0 {
		out[0] = text
		return out
	}
	cursor := 0.0
	for _, r := range runes {
		rw := runeVisualWidth(r)
		px := x0 + ((cursor + rw/2) / totalW)*(x1-x0)
		bestIdx := len(cols) - 1
		for ci, col := range cols {
			if px <= float64(vLines[col+1]) {
				bestIdx = ci
				break
			}
		}
		out[bestIdx] += string(r)
		cursor += rw
	}
	return out
}

func visualRuneWidth(s string) float64 {
	total := 0.0
	for _, r := range s {
		total += runeVisualWidth(r)
	}
	return total
}

func runeVisualWidth(r rune) float64 {
	if r > 0x2E7F {
		return 1.8 // CJK / full-width glyphs are roughly 1.8x ASCII width
	}
	return 1.0
}

// arrangeLinesEnhanced improves the coordinate-only fallback (for borderless
// tables, three-line academic tables, and markdown-style tables) by using
// valley-based column detection when union merging would collapse columns, and
// merging wrapped sub-lines into their parent cell.
func arrangeLinesEnhanced(lines []line) (string, [][]string, *StructuredTable) {
	rows := rowsOf(lines)
	cols, ok := columnsOf(rows)
	if !ok {
		// Retry with histogram-valley column detection on a virtual 1000px grid
		// (handles tables where one long cell spans across column boundaries).
		if vCuts := inferColumnBoundariesFromText(lines, 1000); len(vCuts) >= 3 {
			cols = make([]column, 0, len(vCuts)-1)
			for i := 0; i < len(vCuts)-1; i++ {
				cols = append(cols, column{x0: float64(vCuts[i]) / 1000.0, x1: float64(vCuts[i+1]) / 1000.0})
			}
			// Verify at least 2 rows place items into >= 2 distinct columns.
			spread := 0
			for _, row := range rows {
				seen := make(map[int]bool, len(row))
				for _, l := range row {
					if c := columnOf(cols, l); c >= 0 {
						seen[c] = true
					}
				}
				if len(seen) >= 2 {
					spread++
				}
			}
			ok = spread >= 2
		}
	}
	if !ok {
		out := make([]string, 0, len(rows))
		for _, row := range rows {
			parts := make([]string, 0, len(row))
			for _, l := range row {
				parts = append(parts, strings.TrimSpace(l.text))
			}
			out = append(out, strings.Join(parts, " "))
		}
		return strings.Join(out, "\n"), nil, nil
	}

	table := tableRows(rows, cols)
	// Merge wrapped continuation rows: when a row has text in only 1 column,
	// sits closely below the previous row (vertical gap < 0.75 * line height),
	// and the previous row already has text in that same column (plus other
	// columns), fold it into the previous row's cell instead of creating a
	// sparse broken row.
	table = mergeWrappedRows(rows, table)

	st := structuredFromMatrix(table, TableStyleBorderless)
	return st.TSV(), table, &st
}

func mergeWrappedRows(rows [][]line, table [][]string) [][]string {
	if len(rows) != len(table) || len(table) < 3 {
		return table
	}
	// Estimate normal row-to-row center spacing.
	gaps := make([]float64, 0, len(rows)-1)
	for i := 1; i < len(rows); i++ {
		g := rowMidY(rows[i-1]) - rowMidY(rows[i])
		if g > 0 {
			gaps = append(gaps, g)
		}
	}
	normalGap := median(gaps)
	if normalGap <= 0 {
		return table
	}

	out := make([][]string, 0, len(table))
	out = append(out, table[0])
	for i := 1; i < len(table); i++ {
		cur := table[i]
		prev := out[len(out)-1]
		// Only fold if current row has exactly 1 non-empty cell, previous row
		// has >= 2 non-empty cells (including the same column), and the vertical
		// gap is tighter than a typical row spacing.
		curCol, curNonEmpty := singleNonEmptyCol(cur)
		prevNonEmpty := countNonEmpty(prev)
		dy := rowMidY(rows[i-1]) - rowMidY(rows[i])
		if curNonEmpty == 1 && prevNonEmpty >= 2 && curCol < len(prev) && prev[curCol] != "" && dy > 0 && dy < normalGap*0.72 {
			prev[curCol] = joinCellLines([]string{prev[curCol], cur[curCol]})
			continue
		}
		out = append(out, cur)
	}
	return out
}

func structuredFromMatrix(grid [][]string, style TableStyle) StructuredTable {
	maxCols := 0
	for _, r := range grid {
		if len(r) > maxCols {
			maxCols = len(r)
		}
	}
	st := StructuredTable{
		Rows:    len(grid),
		Columns: maxCols,
		Style:   style,
	}
	for r, row := range grid {
		for c, val := range row {
			if val != "" {
				st.Cells = append(st.Cells, TableCell{
					Row:        r,
					Column:     c,
					RowSpan:    1,
					ColumnSpan: 1,
					Text:       val,
				})
			}
		}
	}
	if len(grid) > 1 && (isExcelColHeaderRow(grid[0]) || isExcelRowIndexCol(grid, false)) {
		st.ExcelChrome = true
		st.Style = TableStyleExcel
	}
	return st
}

// isExcelColHeaderRow checks whether a row looks like Excel's A, B, C, ...
// column header bar (possibly starting at column index 1 when the top-left
// corner cell above row numbers is empty).
func isExcelColHeaderRow(row []string) bool {
	if len(row) < 2 {
		return false
	}
	start := 0
	if strings.TrimSpace(row[0]) == "" {
		start = 1
	}
	if len(row)-start < 2 {
		return false
	}
	first, ok := parseExcelColName(row[start])
	if !ok {
		return false
	}
	for i := start + 1; i < len(row); i++ {
		val, ok := parseExcelColName(row[i])
		if !ok || val != first+(i-start) {
			return false
		}
	}
	return true
}

func parseExcelColName(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if len(s) == 0 || len(s) > 2 {
		return 0, false
	}
	val := 0
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return 0, false
		}
		val = val*26 + int(s[i]-'A') + 1
	}
	return val, true
}

// isExcelRowIndexCol checks whether column 0 is a consecutive 1, 2, 3... (or
// N, N+1, N+2...) row-number rail from Excel.
func isExcelRowIndexCol(grid [][]string, skipFirstRow bool) bool {
	start := 0
	if skipFirstRow {
		start = 1
	}
	if len(grid)-start < 3 {
		return false
	}
	first, ok := parsePositiveInt(grid[start][0])
	if !ok {
		return false
	}
	for r := start + 1; r < len(grid); r++ {
		val, ok := parsePositiveInt(grid[r][0])
		if !ok || val != first+(r-start) {
			return false
		}
	}
	return true
}

func parsePositiveInt(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if len(s) == 0 || len(s) > 6 {
		return 0, false
	}
	val := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		val = val*10 + int(s[i]-'0')
	}
	return val, val > 0
}

// looksLikeFeishuTable recognizes Feishu/Lark Bitable & Sheet tables by subtle
// cues: a shaded header row with column headers + full grid or sequential row
// indices (1, 2, 3...) without Excel A/B/C headers.
func looksLikeFeishuTable(grid [][]string, hasHeader, hasExplicitCols bool) bool {
	if !hasHeader || !hasExplicitCols || len(grid) < 3 {
		return false
	}
	if isExcelRowIndexCol(grid, true) && !isExcelColHeaderRow(grid[0]) {
		return true
	}
	return false
}

// joinCellLines joins multiple OCR fragments inside one cell, omitting spaces
// between CJK characters while keeping spaces between Latin words.
func joinCellLines(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for i, p := range parts {
		if i > 0 && b.Len() > 0 {
			prevRunes := []rune(b.String())
			nextRunes := []rune(p)
			if len(prevRunes) > 0 && len(nextRunes) > 0 &&
				(prevRunes[len(prevRunes)-1] <= 0x2E7F || nextRunes[0] <= 0x2E7F) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(p)
	}
	return b.String()
}

func findInterval(bounds []int, pos float64) int {
	if len(bounds) < 2 {
		return -1
	}
	if pos < float64(bounds[0])-2 || pos > float64(bounds[len(bounds)-1])+2 {
		return -1
	}
	for i := 0; i < len(bounds)-1; i++ {
		if pos >= float64(bounds[i])-1 && pos <= float64(bounds[i+1])+1 {
			return i
		}
	}
	return -1
}

func rowEmpty(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func colEmpty(grid [][]string, rMin, rMax, col int) bool {
	for r := rMin; r <= rMax; r++ {
		if strings.TrimSpace(grid[r][col]) != "" {
			return false
		}
	}
	return true
}

func rowMidY(row []line) float64 {
	if len(row) == 0 {
		return 0
	}
	sum := 0.0
	for _, l := range row {
		sum += l.mid()
	}
	return sum / float64(len(row))
}

func singleNonEmptyCol(row []string) (int, int) {
	col, count := -1, 0
	for i, s := range row {
		if strings.TrimSpace(s) != "" {
			col = i
			count++
		}
	}
	return col, count
}

func countNonEmpty(row []string) int {
	count := 0
	for _, s := range row {
		if strings.TrimSpace(s) != "" {
			count++
		}
	}
	return count
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
