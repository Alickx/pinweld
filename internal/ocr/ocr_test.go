package ocr

import (
	"strings"
	"testing"
)

// TestJoinLinesPlain checks that lines come out from the top down, and that
// two pieces of one line are one line.
func TestJoinLinesPlain(t *testing.T) {
	lines := []line{
		{text: "next", x: 0.1, y: 0.60, w: 0.10, h: 0.05},
		{text: "world", x: 0.35, y: 0.80, w: 0.20, h: 0.05},
		{text: "Hello", x: 0.10, y: 0.80, w: 0.20, h: 0.05},
	}
	if got, want := joinLines(lines), "Hello world\nnext"; got != want {
		t.Errorf("joinLines = %q, want %q", got, want)
	}
}

// TestJoinLinesTable checks that the cells of a table come out in columns,
// tab-separated, with a title over it on its own line.
func TestJoinLinesTable(t *testing.T) {
	lines := []line{
		{text: "People", x: 0.05, y: 0.90, w: 0.20, h: 0.07},
		{text: "Name", x: 0.05, y: 0.80, w: 0.10, h: 0.06},
		{text: "Age", x: 0.40, y: 0.80, w: 0.08, h: 0.06},
		{text: "City", x: 0.70, y: 0.80, w: 0.10, h: 0.06},
		{text: "Alice", x: 0.05, y: 0.60, w: 0.15, h: 0.06},
		{text: "30", x: 0.42, y: 0.60, w: 0.06, h: 0.06},
		{text: "Paris", x: 0.70, y: 0.60, w: 0.12, h: 0.06},
	}
	want := "People\nName\tAge\tCity\nAlice\t30\tParis"
	if got := joinLines(lines); got != want {
		t.Errorf("joinLines = %q, want %q", got, want)
	}
}

// TestJoinLinesEmptyCell checks that a cell a row leaves out keeps the
// columns of the others aligned.
func TestJoinLinesEmptyCell(t *testing.T) {
	lines := []line{
		{text: "A", x: 0.05, y: 0.80, w: 0.05, h: 0.06},
		{text: "B", x: 0.40, y: 0.80, w: 0.05, h: 0.06},
		{text: "C", x: 0.70, y: 0.80, w: 0.05, h: 0.06},
		{text: "A2", x: 0.05, y: 0.60, w: 0.06, h: 0.06},
		{text: "C2", x: 0.70, y: 0.60, w: 0.06, h: 0.06},
	}
	want := "A\tB\tC\nA2\t\tC2"
	if got := joinLines(lines); got != want {
		t.Errorf("joinLines = %q, want %q", got, want)
	}
}

// TestJoinLinesRightAligned checks that numbers lined up by their right
// edges still read as a column.
func TestJoinLinesRightAligned(t *testing.T) {
	lines := []line{
		{text: "Total", x: 0.00, y: 0.80, w: 0.10, h: 0.06},
		{text: "1,200", x: 0.38, y: 0.80, w: 0.12, h: 0.06},
		{text: "Tax", x: 0.00, y: 0.60, w: 0.08, h: 0.06},
		{text: "300", x: 0.44, y: 0.60, w: 0.06, h: 0.06},
	}
	want := "Total\t1,200\nTax\t300"
	if got := joinLines(lines); got != want {
		t.Errorf("joinLines = %q, want %q", got, want)
	}
}

// TestJoinLinesGap checks that text with a gap inside a line stays one line
// when it does not line up with anything.
func TestJoinLinesGap(t *testing.T) {
	lines := []line{
		{text: "The screenshot", x: 0.20, y: 0.50, w: 0.25, h: 0.05},
		{text: "tool", x: 0.52, y: 0.50, w: 0.06, h: 0.05},
	}
	if got, want := joinLines(lines), "The screenshot tool"; got != want {
		t.Errorf("joinLines = %q, want %q", got, want)
	}
}

// TestJoinLinesBlank checks that lines of nothing do not make empty rows.
func TestJoinLinesBlank(t *testing.T) {
	lines := []line{
		{text: "  ", x: 0.1, y: 0.9, w: 0.1, h: 0.05},
		{text: "only", x: 0.1, y: 0.5, w: 0.1, h: 0.05},
	}
	if got, want := joinLines(lines), "only"; got != want {
		t.Errorf("joinLines = %q, want %q", got, want)
	}
	if got := joinLines(nil); got != "" {
		t.Errorf("joinLines of nothing = %q, want empty", got)
	}
}

// TestTableTextKeepsTabs checks the shape of what is copied: tabs between
// the cells, never spaces.
func TestTableTextKeepsTabs(t *testing.T) {
	lines := []line{
		{text: "键盘", x: 0.05, y: 0.80, w: 0.10, h: 0.06},
		{text: "快捷键", x: 0.40, y: 0.80, w: 0.15, h: 0.06},
		{text: "截图", x: 0.05, y: 0.60, w: 0.08, h: 0.06},
		{text: "⌘⇧A", x: 0.40, y: 0.60, w: 0.12, h: 0.06},
	}
	got := joinLines(lines)
	if !strings.Contains(got, "\t") {
		t.Fatalf("a table came out without tabs: %q", got)
	}
	if rows := strings.Split(got, "\n"); len(rows) != 2 {
		t.Errorf("a table of two rows = %q", got)
	}
}
