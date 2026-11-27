// Package ocr reads the text of a picture with the system's Vision
// framework, which every Mac has: no model to download, no server to ask,
// and the languages the user's system knows.
//
// Lines that line up in columns, as a table's cells do, come back as rows of
// tab-separated cells, so that a table pasted into a spreadsheet keeps its
// shape.
package ocr

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"sort"
	"strings"
)

// ErrUnavailable is returned where the system has no Vision framework.
var ErrUnavailable = errors.New("ocr: the system has no text recognition")

// Recognize returns the text of img, the lines of it from the top down, as
// the system reads Chinese, English, Japanese and Korean among others.
func Recognize(img image.Image) (string, error) {
	result, err := Analyze(img, "", false)
	return result.Text, err
}

type Code struct {
	Kind, Value string
}

type Result struct {
	Text                        string
	Codes                       []Code
	Regions                     []Region
	CodeRegions, Faces, Objects []Region
}

type Region struct {
	Text                string
	X, Y, Width, Height float32
}

func (r Result) PlainText() string {
	parts := make([]string, 0, len(r.Codes)+1)
	if strings.TrimSpace(r.Text) != "" {
		parts = append(parts, r.Text)
	}
	for _, code := range r.Codes {
		if code.Value == "" {
			continue
		}
		if strings.TrimSpace(r.Text) == code.Value {
			continue
		}
		parts = append(parts, code.Value)
	}
	return strings.Join(parts, "\n")
}

func Analyze(img image.Image, language string, codes bool) (Result, error) {
	return analyze(img, language, codes, false, false)
}

func AnalyzeContent(img image.Image, language string, privacy bool) (Result, error) {
	return analyze(img, language, true, privacy, false)
}

func DetectObjects(img image.Image) ([]Region, error) {
	result, err := analyze(img, "", false, false, true)
	return result.Objects, err
}

func analyze(img image.Image, language string, codes, faces, objects bool) (Result, error) {
	if img == nil || img.Bounds().Empty() {
		return Result{}, nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return Result{}, err
	}
	return recognizePNG(buf.Bytes(), language, codes, faces, objects)
}

// line is a line of text the system read, and where it is.
type line struct {
	text string
	// x, y, w and h are its box in the picture, from 0 to 1, y from the
	// bottom up, as Vision gives them.
	x, y, w, h float64
}

func (l line) top() float64   { return l.y + l.h }
func (l line) mid() float64   { return l.y + l.h/2 }
func (l line) right() float64 { return l.x + l.w }

// column is a range of the picture a table's cells share.
type column struct{ x0, x1 float64 }

// joinLines arranges the lines the system read: the rows of a table as
// tab-separated cells, and anything else one line at a time, from the top
// down and left to right within a line.
func joinLines(lines []line) string {
	lines = withoutBlanks(lines)
	if len(lines) == 0 {
		return ""
	}
	rows := rowsOf(lines)
	if cols, ok := columnsOf(rows); ok {
		return tableText(rows, cols)
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		parts := make([]string, 0, len(row))
		for _, l := range row {
			parts = append(parts, strings.TrimSpace(l.text))
		}
		out = append(out, strings.Join(parts, " "))
	}
	return strings.Join(out, "\n")
}

// withoutBlanks drops the lines that hold nothing, where they are.
func withoutBlanks(lines []line) []line {
	out := lines[:0]
	for _, l := range lines {
		if strings.TrimSpace(l.text) != "" {
			out = append(out, l)
		}
	}
	return out
}

// rowsOf groups the lines into rows, from the top down, each row's lines
// from the left: lines whose middles sit within half a line of each other
// are on the same row.
func rowsOf(lines []line) [][]line {
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].mid() != lines[j].mid() {
			return lines[i].mid() > lines[j].mid()
		}
		return lines[i].x < lines[j].x
	})
	heights := make([]float64, len(lines))
	for i, l := range lines {
		heights[i] = l.h
	}
	tol := median(heights) * 0.6
	var rows [][]line
	mid := 0.0
	for i, l := range lines {
		if i == 0 || abs(l.mid()-mid) > tol {
			rows = append(rows, nil)
			mid = l.mid()
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], l)
	}
	for _, row := range rows {
		sort.SliceStable(row, func(i, j int) bool { return row[i].x < row[j].x })
	}
	return rows
}

// columnsOf returns the columns the rows form, and whether they form a
// table: two or more columns, which two rows at least reach across. Only
// rows of several cells say what the columns are, so that a title over a
// table does not read as one.
func columnsOf(rows [][]line) ([]column, bool) {
	var wide []line
	rowsWide := 0
	for _, row := range rows {
		if len(row) < 2 {
			continue
		}
		rowsWide++
		wide = append(wide, row...)
	}
	if rowsWide < 2 {
		return nil, false
	}
	cols := mergeColumns(wide)
	if len(cols) < 2 {
		return nil, false
	}
	// Two rows at least must put their cells in different columns: text
	// that merely had a gap in it is one column still.
	spread := 0
	for _, row := range rows {
		seen := make(map[int]bool, len(row))
		for _, l := range row {
			seen[columnOf(cols, l)] = true
		}
		delete(seen, -1)
		if len(seen) >= 2 {
			spread++
		}
	}
	if spread < 2 {
		return nil, false
	}
	return cols, true
}

// mergeColumns gathers the boxes of the lines into columns: those that
// overlap, or come within a character of each other, are one column.
func mergeColumns(lines []line) []column {
	cols := make([]column, 0, len(lines))
	for _, l := range lines {
		cols = append(cols, column{x0: l.x, x1: l.right()})
	}
	sort.Slice(cols, func(i, j int) bool { return cols[i].x0 < cols[j].x0 })
	gap := medianCharWidth(lines) * 0.8
	out := cols[:0]
	for _, c := range cols {
		if n := len(out); n > 0 && c.x0 <= out[n-1].x1+gap {
			out[n-1].x1 = max(out[n-1].x1, c.x1)
			continue
		}
		out = append(out, c)
	}
	return out
}

// columnOf returns the column a line falls in, -1 for none.
func columnOf(cols []column, l line) int {
	best, overlap := -1, 0.0
	for i, c := range cols {
		if o := min(l.right(), c.x1) - max(l.x, c.x0); o > overlap {
			best, overlap = i, o
		}
	}
	return best
}

// tableText puts each row in the cells of its columns, tab-separated, with
// the cells a row leaves empty still in their place.
func tableText(rows [][]line, cols []column) string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, len(cols))
		var extra []string
		for _, l := range row {
			i := columnOf(cols, l)
			if i < 0 {
				extra = append(extra, strings.TrimSpace(l.text))
				continue
			}
			if cells[i] != "" {
				cells[i] += " "
			}
			cells[i] += strings.TrimSpace(l.text)
		}
		last := len(cells) - 1
		for last >= 0 && cells[last] == "" {
			last--
		}
		line := strings.Join(cells[:last+1], "\t")
		if len(extra) > 0 {
			if line != "" {
				line += "\t"
			}
			line += strings.Join(extra, " ")
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// medianCharWidth returns how wide a character of the lines is, in the
// picture's units: the middle of the widths each line's characters take.
func medianCharWidth(lines []line) float64 {
	widths := make([]float64, 0, len(lines))
	for _, l := range lines {
		if n := len([]rune(strings.TrimSpace(l.text))); n > 0 && l.w > 0 {
			widths = append(widths, l.w/float64(n))
		}
	}
	if len(widths) == 0 {
		return 0.02
	}
	return median(widths)
}

// median returns the middle of the values, which it sorts.
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sort.Float64s(values)
	return values[len(values)/2]
}

// abs is the absolute value of a float.
func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
