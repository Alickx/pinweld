package onnxocr

import (
	"image"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
	"snipaste/internal/ocr"
)

const slanetInputSize = 488

// preprocessSLANet resizes img keeping aspect ratio so max(w, h) == 488,
// normalizes BGR with ImageNet mean/std, and zero-pads right/bottom to 488x488
// (matching RapidTable SLANet_plus preprocessing).
func preprocessSLANet(img image.Image) (data []float32, shape []int64, maxSide float64) {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	maxSide = float64(max(srcW, srcH))
	ratio := float64(slanetInputSize) / maxSide
	resizedW := max(1, min(slanetInputSize, int(math.Round(float64(srcW)*ratio))))
	resizedH := max(1, min(slanetInputSize, int(math.Round(float64(srcH)*ratio))))

	resized := image.NewRGBA(image.Rect(0, 0, resizedW, resizedH))
	draw.BiLinear.Scale(resized, resized.Bounds(), img, b, draw.Src, nil)

	const plane = slanetInputSize * slanetInputSize
	data = make([]float32, 3*plane) // zero-padded right/bottom
	for y := 0; y < resizedH; y++ {
		dstRow := y * slanetInputSize
		pixRow := y * resized.Stride
		for x := 0; x < resizedW; x++ {
			off := pixRow + x*4
			r := float32(resized.Pix[off]) / 255.0
			g := float32(resized.Pix[off+1]) / 255.0
			bl := float32(resized.Pix[off+2]) / 255.0
			idx := dstRow + x
			data[idx] = (bl - imageNetMean[0]) / imageNetStd[0]
			data[plane+idx] = (g - imageNetMean[1]) / imageNetStd[1]
			data[2*plane+idx] = (r - imageNetMean[2]) / imageNetStd[2]
		}
	}
	return data, []int64{1, 3, slanetInputSize, slanetInputSize}, maxSide
}

// buildSLANetDict converts the model's "character" metadata into the exact
// token table used by RapidTable / PaddleOCR TableLabelDecode (merge_no_span_structure=true).
func buildSLANetDict(rawMeta string) []string {
	lines := strings.Split(strings.ReplaceAll(rawMeta, "\r\n", "\n"), "\n")
	dict := make([]string, 0, len(lines)+4)
	hasEmptyTD := false
	for _, tok := range lines {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		// merge_no_span_structure merges <td> and </td> into <td></td>.
		if tok == "<td>" {
			continue
		}
		if tok == "<td></td>" {
			hasEmptyTD = true
		}
		dict = append(dict, tok)
	}
	if !hasEmptyTD {
		dict = append(dict, "<td></td>")
	}
	// Prefix "sos" and suffix "eos".
	out := make([]string, 0, len(dict)+2)
	out = append(out, "sos")
	out = append(out, dict...)
	out = append(out, "eos")
	return out
}

// slaCellBox is an axis-aligned cell bbox predicted by SLANet_plus in source
// image pixel coordinates.
type slaCellBox struct {
	X0, Y0, X1, Y1 float64
}

// decodeSLANet decodes the two SLANet_plus output tensors:
//   - locTensor:   [1, T, 8] (4 corner points x0,y0..x3,y3 in [0,1] of padded 488x488)
//   - strucTensor: [1, T, V] (logits/probs over structure token vocab)
//
// It returns the ordered HTML structure tokens and one bbox per table cell
// (tokens "<td></td>" or "<td").
func decodeSLANet(locData []float32, locShape []int64, strucData []float32, strucShape []int64, dict []string, maxSide float64) ([]string, []slaCellBox) {
	if len(strucShape) < 3 || len(locShape) < 3 || len(dict) == 0 {
		return nil, nil
	}
	steps := int(strucShape[1])
	vocab := int(strucShape[2])
	locDim := int(locShape[2])
	if steps <= 0 || vocab <= 0 || locDim < 4 {
		return nil, nil
	}
	eosIdx := len(dict) - 1

	tokens := make([]string, 0, steps)
	var cellBoxes []slaCellBox
	for t := 0; t < steps; t++ {
		if (t+1)*vocab > len(strucData) || (t+1)*locDim > len(locData) {
			break
		}
		row := strucData[t*vocab : (t+1)*vocab]
		bestIdx := 0
		bestVal := row[0]
		for v := 1; v < vocab; v++ {
			if row[v] > bestVal {
				bestVal = row[v]
				bestIdx = v
			}
		}
		if bestIdx == 0 {
			continue // sos
		}
		if bestIdx == eosIdx {
			break
		}
		if bestIdx >= len(dict) {
			continue
		}
		tok := dict[bestIdx]
		if tok == "<td></td>" || tok == "<td" {
			loc := locData[t*locDim : (t+1)*locDim]
			box := quadToCellBox(loc, maxSide)
			cellBoxes = append(cellBoxes, box)
		}
		tokens = append(tokens, tok)
	}
	return tokens, cellBoxes
}

func quadToCellBox(loc []float32, maxSide float64) slaCellBox {
	if len(loc) >= 8 {
		minX, maxX := float64(loc[0]), float64(loc[0])
		minY, maxY := float64(loc[1]), float64(loc[1])
		for i := 2; i < 8; i += 2 {
			x, y := float64(loc[i]), float64(loc[i+1])
			if x < minX {
				minX = x
			}
			if x > maxX {
				maxX = x
			}
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
		return slaCellBox{
			X0: minX * maxSide,
			Y0: minY * maxSide,
			X1: maxX * maxSide,
			Y1: maxY * maxSide,
		}
	}
	return slaCellBox{
		X0: float64(loc[0]) * maxSide,
		Y0: float64(loc[1]) * maxSide,
		X1: float64(loc[2]) * maxSide,
		Y1: float64(loc[3]) * maxSide,
	}
}

type ocrSpan struct {
	Text           string
	X0, Y0, X1, Y1 float64
}

var (
	reRowSpan = regexp.MustCompile(`rowspan\s*=\s*["']?(\d+)`)
	reColSpan = regexp.MustCompile(`colspan\s*=\s*["']?(\d+)`)
)

// assembleSLANetTable parses SLANet_plus HTML structure tokens (including
// rowspan/colspan attributes) and matches PP-OCRv4 text spans onto the
// predicted cell bounding boxes, returning an ocr.StructuredTable.
func assembleSLANetTable(tokens []string, cellBoxes []slaCellBox, spans []ocrSpan) (ocr.StructuredTable, bool) {
	if len(tokens) == 0 || len(cellBoxes) == 0 {
		return ocr.StructuredTable{}, false
	}

	// Match each OCR text span to its best-fitting cell box using IOU + center
	// containment + L1 distance fallback (mirroring RapidTable TableMatch).
	cellSpans := make([][]ocrSpan, len(cellBoxes))
	for _, sp := range spans {
		if strings.TrimSpace(sp.Text) == "" {
			continue
		}
		bestIdx := matchSpanToCell(sp, cellBoxes)
		if bestIdx >= 0 {
			cellSpans[bestIdx] = append(cellSpans[bestIdx], sp)
		}
	}

	cellTexts := make([]string, len(cellBoxes))
	for i, list := range cellSpans {
		if len(list) == 0 {
			continue
		}
		sort.SliceStable(list, func(a, b int) bool {
			ha := list[a].Y1 - list[a].Y0
			hb := list[b].Y1 - list[b].Y0
			cyA := (list[a].Y0 + list[a].Y1) / 2
			cyB := (list[b].Y0 + list[b].Y1) / 2
			if math.Abs(cyA-cyB) > math.Min(ha, hb)*0.55 {
				return cyA < cyB
			}
			return list[a].X0 < list[b].X0
		})
		parts := make([]string, 0, len(list))
		for _, it := range list {
			if t := strings.TrimSpace(it.Text); t != "" {
				parts = append(parts, t)
			}
		}
		cellTexts[i] = joinTableParts(parts)
	}

	// Walk the HTML structure tokens to build (row, col, rowSpan, colSpan) cells.
	// SLANet emits either "<td></td>" (1x1 cell) or "<td", " colspan=\"2\"",
	// " rowspan=\"2\"", ">", "</td>".
	var cells []ocr.TableCell
	occupied := map[[2]int]bool{}
	row := -1
	col := 0
	maxCols := 0
	cellCursor := 0

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok {
		case "<tr>":
			row++
			col = 0
		case "<td></td>":
			if row < 0 {
				row = 0
			}
			for occupied[[2]int{row, col}] {
				col++
			}
			text := ""
			if cellCursor < len(cellTexts) {
				text = cellTexts[cellCursor]
			}
			cellCursor++
			occupied[[2]int{row, col}] = true
			cells = append(cells, ocr.TableCell{
				Row: row, Column: col, RowSpan: 1, ColumnSpan: 1, Text: text,
			})
			col++
			if col > maxCols {
				maxCols = col
			}
		case "<td":
			if row < 0 {
				row = 0
			}
			for occupied[[2]int{row, col}] {
				col++
			}
			// Consume attribute tokens up to ">".
			var attr strings.Builder
			for i+1 < len(tokens) {
				i++
				if tokens[i] == ">" || tokens[i] == "</td>" {
					break
				}
				attr.WriteString(tokens[i])
			}
			rs, cs := parseSpans(attr.String())
			text := ""
			if cellCursor < len(cellTexts) {
				text = cellTexts[cellCursor]
			}
			cellCursor++
			for dr := 0; dr < rs; dr++ {
				for dc := 0; dc < cs; dc++ {
					occupied[[2]int{row + dr, col + dc}] = true
				}
			}
			cells = append(cells, ocr.TableCell{
				Row: row, Column: col, RowSpan: rs, ColumnSpan: cs, Text: text,
			})
			col += cs
			if col > maxCols {
				maxCols = col
			}
		}
	}

	rows := row + 1
	// Include any cells whose rowspan extends past the last <tr>.
	for _, c := range cells {
		if c.Row+c.RowSpan > rows {
			rows = c.Row + c.RowSpan
		}
		if c.Column+c.ColumnSpan > maxCols {
			maxCols = c.Column + c.ColumnSpan
		}
	}
	if rows < 2 || maxCols < 2 || len(cells) == 0 {
		return ocr.StructuredTable{}, false
	}

	// Ensure at least 2 non-empty cells exist so non-table screenshots aren't
	// forced into empty phantom tables.
	nonEmpty := 0
	for _, c := range cells {
		if strings.TrimSpace(c.Text) != "" {
			nonEmpty++
		}
	}
	if nonEmpty < 2 {
		return ocr.StructuredTable{}, false
	}

	return ocr.StructuredTable{
		Rows:      rows,
		Columns:   maxCols,
		Cells:     cells,
		Style:     ocr.TableStyleExcel,
		HasHeader: true,
	}, true
}

func parseSpans(attr string) (rowSpan, colSpan int) {
	rowSpan, colSpan = 1, 1
	if m := reRowSpan.FindStringSubmatch(attr); len(m) == 2 {
		if v, err := strconv.Atoi(m[1]); err == nil && v >= 1 && v <= 64 {
			rowSpan = v
		}
	}
	if m := reColSpan.FindStringSubmatch(attr); len(m) == 2 {
		if v, err := strconv.Atoi(m[1]); err == nil && v >= 1 && v <= 64 {
			colSpan = v
		}
	}
	return rowSpan, colSpan
}

func matchSpanToCell(sp ocrSpan, boxes []slaCellBox) int {
	spArea := math.Max(1, (sp.X1-sp.X0)*(sp.Y1-sp.Y0))
	cx := (sp.X0 + sp.X1) / 2
	cy := (sp.Y0 + sp.Y1) / 2

	bestIdx := -1
	bestIOA := 0.0 // intersection over OCR box area (prefers containing cell)
	for i, b := range boxes {
		ix0 := math.Max(sp.X0, b.X0)
		iy0 := math.Max(sp.Y0, b.Y0)
		ix1 := math.Min(sp.X1, b.X1)
		iy1 := math.Min(sp.Y1, b.Y1)
		if ix1 > ix0 && iy1 > iy0 {
			inter := (ix1 - ix0) * (iy1 - iy0)
			ioa := inter / spArea
			if ioa > bestIOA {
				bestIOA = ioa
				bestIdx = i
			}
		}
	}
	if bestIdx >= 0 && bestIOA >= 0.25 {
		return bestIdx
	}

	// Fallback: nearest cell by center distance (within reasonable tolerance).
	bestDist := math.MaxFloat64
	for i, b := range boxes {
		bcx := (b.X0 + b.X1) / 2
		bcy := (b.Y0 + b.Y1) / 2
		dist := math.Abs(cx-bcx) + math.Abs(cy-bcy)*2.0
		if dist < bestDist {
			bestDist = dist
			bestIdx = i
		}
	}
	return bestIdx
}

func joinTableParts(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			prev := []rune(parts[i-1])
			cur := []rune(p)
			if len(prev) > 0 && len(cur) > 0 && needsSpaceBetween(prev[len(prev)-1], cur[0]) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(p)
	}
	return b.String()
}

func needsSpaceBetween(a, b rune) bool {
	return isASCIIWord(a) && isASCIIWord(b)
}

func isASCIIWord(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}
