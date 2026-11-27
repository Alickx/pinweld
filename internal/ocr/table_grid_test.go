package ocr

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"
)

func drawRectFill(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	draw.Draw(img, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
}

func drawHLine(img *image.RGBA, y, x0, x1 int, c color.RGBA) {
	drawRectFill(img, image.Rect(x0, y, x1, y+1), c)
}

func drawVLine(img *image.RGBA, x, y0, y1 int, c color.RGBA) {
	drawRectFill(img, image.Rect(x, y0, x+1, y1), c)
}

func normRegion(w, h, x0, y0, x1, y1 int, text string) Region {
	return Region{
		Text:   text,
		X:      float32(x0) / float32(w),
		Y:      float32(y0) / float32(h),
		Width:  float32(x1-x0) / float32(w),
		Height: float32(y1-y0) / float32(h),
	}
}

// TestExcelGridWithMergedHeaderAndEmptyCells verifies:
// 1. Light-gray Excel #D4D4D4 gridlines are detected accurately.
// 2. A merged header spanning columns 0..2 has ColumnSpan == 3.
// 3. Empty cells preserve column alignment.
// 4. Multi-line wrapped text inside one cell stays in the same cell.
// 5. A single OCR observation spanning across an internal vertical gridline
//    is split back into the individual cells.
func TestExcelGridWithMergedHeaderAndEmptyCells(t *testing.T) {
	const w, h = 480, 240
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{255, 255, 255, 255}
	gridColor := color.RGBA{212, 212, 212, 255} // Excel #D4D4D4
	drawRectFill(img, img.Bounds(), bg)

	// 4 rows (y: 20, 70, 120, 180, 220) x 3 cols (x: 20, 170, 320, 460).
	ys := []int{20, 70, 120, 180, 220}
	xs := []int{20, 170, 320, 460}
	for _, y := range ys {
		drawHLine(img, y, xs[0], xs[len(xs)-1]+1, gridColor)
	}
	// Outer vertical borders span all rows; interior vertical borders start at
	// row 1 (y=70) so row 0 is merged across all 3 columns.
	drawVLine(img, xs[0], ys[0], ys[len(ys)-1]+1, gridColor)
	drawVLine(img, xs[3], ys[0], ys[len(ys)-1]+1, gridColor)
	drawVLine(img, xs[1], ys[1], ys[len(ys)-1]+1, gridColor)
	drawVLine(img, xs[2], ys[1], ys[len(ys)-1]+1, gridColor)

	regions := []Region{
		// Row 0: merged title
		normRegion(w, h, 180, 35, 300, 55, "2026 销售汇总"),
		// Row 1: header (simulate OCR merging two adjacent cells into one box!)
		normRegion(w, h, 40, 85, 280, 105, "产品 数量"),
		normRegion(w, h, 350, 85, 430, 105, "金额"),
		// Row 2: wrapped text inside col 0, empty col 1, value in col 2
		normRegion(w, h, 30, 130, 150, 148, "旗舰版"),
		normRegion(w, h, 30, 152, 150, 170, "年度订阅"),
		normRegion(w, h, 350, 140, 440, 160, "12,800"),
		// Row 3: normal row
		normRegion(w, h, 30, 190, 120, 210, "标准版"),
		normRegion(w, h, 190, 190, 240, 210, "42"),
		normRegion(w, h, 350, 190, 430, 210, "6,400"),
	}

	tsv, matrix, st := buildTableWithImage(img, regions)
	if st == nil {
		t.Fatal("expected structured table for Excel grid")
	}
	if st.Rows != 4 || st.Columns != 3 {
		t.Fatalf("got %dx%d, want 4x3; tsv=%q", st.Rows, st.Columns, tsv)
	}
	// Verify merged header cell.
	var foundMerge bool
	for _, c := range st.Cells {
		if c.Row == 0 && c.Column == 0 {
			if c.ColumnSpan != 3 || c.Text != "2026 销售汇总" {
				t.Fatalf("merged header = %+v, want ColumnSpan=3", c)
			}
			foundMerge = true
		}
	}
	if !foundMerge {
		t.Fatal("missing merged header cell at (0,0)")
	}
	// Row 1 should have split "产品 数量" across col 0 and col 1.
	if matrix[1][0] != "产品" || matrix[1][1] != "数量" || matrix[1][2] != "金额" {
		t.Fatalf("row 1 split failed: %#v", matrix[1])
	}
	// Row 2 wrapped lines merged in col 0, empty col 1 preserved, col 2 intact.
	if matrix[2][0] != "旗舰版年度订阅" || matrix[2][1] != "" || matrix[2][2] != "12,800" {
		t.Fatalf("row 2 wrapped/empty cell mismatch: %#v", matrix[2])
	}
	if matrix[3][0] != "标准版" || matrix[3][1] != "42" || matrix[3][2] != "6,400" {
		t.Fatalf("row 3 mismatch: %#v", matrix[3])
	}
}

// TestExcelChromeStripping checks that Excel's A/B/C column bar and 1/2/3 row
// index rail are detected and cleanly stripped when requested.
func TestExcelChromeStripping(t *testing.T) {
	const w, h = 420, 220
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	drawRectFill(img, img.Bounds(), color.RGBA{255, 255, 255, 255})
	headerBg := color.RGBA{242, 242, 242, 255}
	gridColor := color.RGBA{212, 212, 212, 255}

	ys := []int{10, 50, 100, 150, 200}
	xs := []int{10, 60, 180, 300, 410}
	drawRectFill(img, image.Rect(xs[0], ys[0], xs[4], ys[1]), headerBg)
	drawRectFill(img, image.Rect(xs[0], ys[0], xs[1], ys[4]), headerBg)
	for _, y := range ys {
		drawHLine(img, y, xs[0], xs[4]+1, gridColor)
	}
	for _, x := range xs {
		drawVLine(img, x, ys[0], ys[4]+1, gridColor)
	}

	regions := []Region{
		normRegion(w, h, 105, 22, 130, 40, "A"),
		normRegion(w, h, 225, 22, 250, 40, "B"),
		normRegion(w, h, 345, 22, 370, 40, "C"),

		normRegion(w, h, 28, 66, 44, 84, "1"),
		normRegion(w, h, 80, 66, 140, 84, "姓名"),
		normRegion(w, h, 200, 66, 260, 84, "部门"),
		normRegion(w, h, 320, 66, 380, 84, "分数"),

		normRegion(w, h, 28, 116, 44, 134, "2"),
		normRegion(w, h, 80, 116, 140, 134, "张三"),
		normRegion(w, h, 200, 116, 260, 134, "研发"),
		normRegion(w, h, 320, 116, 360, 134, "95"),

		normRegion(w, h, 28, 166, 44, 184, "3"),
		normRegion(w, h, 80, 166, 140, 184, "李四"),
		normRegion(w, h, 200, 166, 260, 184, "设计"),
		normRegion(w, h, 320, 166, 360, 184, "92"),
	}

	_, _, st := buildTableWithImage(img, regions)
	if st == nil || !st.ExcelChrome || st.Style != TableStyleExcel {
		t.Fatalf("expected ExcelChrome detection, got %+v", st)
	}
	clean := st.StripExcelChrome()
	if clean.Rows != 3 || clean.Columns != 3 {
		t.Fatalf("stripped size = %dx%d, want 3x3", clean.Rows, clean.Columns)
	}
	want := "姓名\t部门\t分数\n张三\t研发\t95\n李四\t设计\t92"
	if got := clean.TSV(); got != want {
		t.Fatalf("stripped TSV = %q, want %q", got, want)
	}
}

// TestWebAdminTableHorizontalRulesAndZebra tests a web admin dashboard table
// (Ant Design / Element Plus style): shaded header + horizontal row dividers
// or zebra striping, NO vertical borders, plus a long value in one column.
func TestWebAdminTableHorizontalRulesAndZebra(t *testing.T) {
	const w, h = 600, 220
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	white := color.RGBA{255, 255, 255, 255}
	headerBg := color.RGBA{245, 247, 250, 255} // Element Plus #F5F7FA
	zebraBg := color.RGBA{249, 250, 252, 255}
	rule := color.RGBA{235, 238, 245, 255} // #EBEEF5

	drawRectFill(img, img.Bounds(), white)
	drawRectFill(img, image.Rect(10, 10, 590, 60), headerBg)
	drawRectFill(img, image.Rect(10, 110, 590, 160), zebraBg)
	for _, y := range []int{60, 110, 160, 210} {
		drawHLine(img, y, 10, 590, rule)
	}

	regions := []Region{
		normRegion(w, h, 24, 26, 90, 44, "订单号"),
		normRegion(w, h, 200, 26, 260, 44, "状态"),
		normRegion(w, h, 360, 26, 440, 44, "更新时间"),

		normRegion(w, h, 24, 76, 140, 94, "ORD-1001"),
		normRegion(w, h, 200, 76, 255, 94, "已支付"),
		normRegion(w, h, 360, 76, 510, 94, "2026-11-27 10:00"),

		normRegion(w, h, 24, 126, 140, 144, "ORD-1002"),
		normRegion(w, h, 200, 126, 255, 144, "待发货"),
		normRegion(w, h, 360, 126, 510, 144, "2026-11-27 11:30"),

		normRegion(w, h, 24, 176, 140, 194, "ORD-1003"),
		normRegion(w, h, 200, 176, 255, 194, "已完成"),
		normRegion(w, h, 360, 176, 510, 194, "2026-11-27 12:45"),
	}

	tsv, _, st := buildTableWithImage(img, regions)
	if st == nil || st.Style != TableStyleWeb {
		t.Fatalf("expected web table style, got %+v", st)
	}
	if st.Rows != 4 || st.Columns != 3 {
		t.Fatalf("got %dx%d, want 4x3; tsv=%q", st.Rows, st.Columns, tsv)
	}
	if !strings.Contains(tsv, "ORD-1002\t待发货\t2026-11-27 11:30") {
		t.Fatalf("unexpected web table TSV:\n%s", tsv)
	}
}

// TestFeishuBitableStyle verifies Feishu/Lark Bitable (shaded header + full
// subtle borders + sequential row indices without A/B/C bar) is detected cleanly.
func TestFeishuBitableStyle(t *testing.T) {
	const w, h = 520, 210
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	white := color.RGBA{255, 255, 255, 255}
	headerBg := color.RGBA{245, 246, 247, 255} // Feishu #F5F6F7
	border := color.RGBA{222, 224, 227, 255}   // Feishu #DEE0E3

	drawRectFill(img, img.Bounds(), white)
	drawRectFill(img, image.Rect(10, 10, 510, 55), headerBg)
	ys := []int{10, 55, 105, 155, 200}
	xs := []int{10, 60, 230, 360, 510}
	for _, y := range ys {
		drawHLine(img, y, xs[0], xs[4]+1, border)
	}
	for _, x := range xs {
		drawVLine(img, x, ys[0], ys[4]+1, border)
	}

	regions := []Region{
		normRegion(w, h, 75, 24, 145, 42, "任务名称"),
		normRegion(w, h, 245, 24, 305, 42, "负责人"),
		normRegion(w, h, 375, 24, 435, 42, "优先级"),

		normRegion(w, h, 26, 72, 42, 90, "1"),
		normRegion(w, h, 75, 72, 200, 90, "接入表格识别"),
		normRegion(w, h, 245, 72, 295, 90, "王五"),
		normRegion(w, h, 375, 72, 405, 90, "P0"),

		normRegion(w, h, 26, 122, 42, 140, "2"),
		normRegion(w, h, 75, 122, 200, 140, "适配 Windows"),
		normRegion(w, h, 245, 122, 295, 140, "赵六"),
		normRegion(w, h, 375, 122, 405, 140, "P1"),

		normRegion(w, h, 26, 170, 42, 188, "3"),
		normRegion(w, h, 75, 170, 200, 188, "导出 Markdown"),
		normRegion(w, h, 245, 170, 295, 188, "钱七"),
		normRegion(w, h, 375, 170, 405, 188, "P2"),
	}

	tsv, _, st := buildTableWithImage(img, regions)
	if st == nil || st.Style != TableStyleFeishu {
		t.Fatalf("expected Feishu table style, got %+v", st)
	}
	if st.Rows != 4 || st.Columns != 4 {
		t.Fatalf("got %dx%d, want 4x4; tsv=%q", st.Rows, st.Columns, tsv)
	}
	if !strings.Contains(tsv, "2\t适配 Windows\t赵六\tP1") {
		t.Fatalf("unexpected Feishu TSV:\n%s", tsv)
	}
}

// TestBorderlessWrappedCellFolding verifies that the coordinate-only fallback
// folds wrapped continuation lines into their parent cell instead of emitting
// broken sparse rows.
func TestBorderlessWrappedCellFolding(t *testing.T) {
	lines := []line{
		{text: "Item", x: 0.05, y: 0.85, w: 0.12, h: 0.05},
		{text: "Note", x: 0.40, y: 0.85, w: 0.12, h: 0.05},
		{text: "Price", x: 0.78, y: 0.85, w: 0.12, h: 0.05},

		{text: "Plan A", x: 0.05, y: 0.65, w: 0.15, h: 0.05},
		{text: "Includes cloud", x: 0.40, y: 0.65, w: 0.25, h: 0.05},
		{text: "$20", x: 0.78, y: 0.65, w: 0.08, h: 0.05},
		// Wrapped second line under Note (closely below y=0.65)
		{text: "sync support", x: 0.40, y: 0.57, w: 0.22, h: 0.05},

		{text: "Plan B", x: 0.05, y: 0.35, w: 0.15, h: 0.05},
		{text: "Local only", x: 0.40, y: 0.35, w: 0.20, h: 0.05},
		{text: "$10", x: 0.78, y: 0.35, w: 0.08, h: 0.05},
	}

	tsv, matrix, st := arrangeLinesEnhanced(lines)
	if st == nil || len(matrix) != 3 {
		t.Fatalf("expected 3 folded rows, got %d; tsv=%q", len(matrix), tsv)
	}
	if matrix[1][1] != "Includes cloud sync support" {
		t.Fatalf("wrapped cell = %q, want %q", matrix[1][1], "Includes cloud sync support")
	}
}
