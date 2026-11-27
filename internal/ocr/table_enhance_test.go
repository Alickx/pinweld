package ocr

import (
	"image"
	"image/color"
	"testing"
)

func TestLocateTableROIWithMargins(t *testing.T) {
	// Simulate a 640x420 window screenshot where an Excel table occupies
	// [180..540, 120..300] (only ~36% of image width / ~43% of height).
	const w, h = 640, 420
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	drawRectFill(img, img.Bounds(), color.RGBA{248, 249, 250, 255})
	gridColor := color.RGBA{205, 205, 205, 255}

	ys := []int{120, 160, 200, 240, 280}
	xs := []int{180, 300, 420, 540}
	drawRectFill(img, image.Rect(xs[0], ys[0], xs[len(xs)-1], ys[len(ys)-1]), color.RGBA{255, 255, 255, 255})
	for _, y := range ys {
		drawHLine(img, y, xs[0], xs[len(xs)-1]+1, gridColor)
	}
	for _, x := range xs {
		drawVLine(img, x, ys[0], ys[len(ys)-1]+1, gridColor)
	}

	grid, ok := detectVisualGrid(img)
	if !ok {
		t.Fatal("expected visual grid to be detected inside wider screenshot via ROI")
	}
	if len(grid.hLines) < 5 || len(grid.vLines) < 4 {
		t.Fatalf("unexpected grid lines: h=%v v=%v", grid.hLines, grid.vLines)
	}
}

func TestPrepareTableOCRImageErasesLinesAndUpscales(t *testing.T) {
	const w, h = 360, 140
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	drawRectFill(img, img.Bounds(), color.RGBA{255, 255, 255, 255})
	gridColor := color.RGBA{190, 190, 190, 255}
	// Small 24px rows -> should trigger 2x upscale.
	ys := []int{10, 34, 58, 82, 106, 130}
	xs := []int{10, 120, 230, 350}
	for _, y := range ys {
		drawHLine(img, y, xs[0], xs[len(xs)-1]+1, gridColor)
	}
	for _, x := range xs {
		drawVLine(img, x, ys[0], ys[len(ys)-1]+1, gridColor)
	}

	grid, ok := detectVisualGrid(img)
	if !ok {
		t.Fatal("expected grid detection")
	}
	cleaned := eraseGridLines(img, grid)
	// Interior gridline at (60, 34) should now match white background.
	px := cleaned.RGBAAt(60, 34)
	if px.R < 245 || px.G < 245 || px.B < 245 {
		t.Fatalf("expected gridline pixel to be erased near white, got %+v", px)
	}

	prepared := prepareTableOCRImage(img, grid)
	if prepared.Bounds().Dx() != w*2 || prepared.Bounds().Dy() != h*2 {
		t.Fatalf("expected 2x upscaled image (%dx%d), got %v", w*2, h*2, prepared.Bounds())
	}
}

func TestRefineSuspectCellsRecoversMissedDigit(t *testing.T) {
	const w, h = 360, 150
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	drawRectFill(img, img.Bounds(), color.RGBA{255, 255, 255, 255})
	gridColor := color.RGBA{200, 200, 200, 255}
	ys := []int{10, 50, 90, 130}
	xs := []int{10, 130, 240, 350}
	for _, y := range ys {
		drawHLine(img, y, xs[0], xs[len(xs)-1]+1, gridColor)
	}
	for _, x := range xs {
		drawVLine(img, x, ys[0], ys[len(ys)-1]+1, gridColor)
	}
	// Draw dark "ink" pixels in cell (row=1, col=1) -> x in [130..240], y in [50..90]
	// that our primary OCR pass supposedly missed.
	drawRectFill(img, image.Rect(175, 62, 188, 78), color.RGBA{20, 20, 20, 255})

	grid, ok := detectVisualGrid(img)
	if !ok {
		t.Fatal("expected visual grid")
	}
	regions := []Region{
		normRegion(w, h, 20, 20, 100, 40, "项目"),
		normRegion(w, h, 140, 20, 220, 40, "数量"),
		normRegion(w, h, 250, 20, 330, 40, "状态"),
		normRegion(w, h, 20, 60, 100, 80, "A"),
		// (1,1) intentionally missing from initial regions!
		normRegion(w, h, 250, 60, 330, 80, "正常"),
		normRegion(w, h, 20, 100, 100, 120, "B"),
		normRegion(w, h, 140, 100, 200, 120, "12"),
		normRegion(w, h, 250, 100, 330, 120, "完成"),
	}
	lines := withoutBlanks(regionsToLines(regions))
	st, rOff, cOff, ok := reconstructFromGridWithOffsets(grid, lines)
	if !ok {
		t.Fatal("reconstructFromGridWithOffsets failed")
	}
	if got := st.Grid()[1][1]; got != "" {
		t.Fatalf("expected (1,1) initially empty, got %q", got)
	}

	called := 0
	refineSuspectCells(img, grid, &st, rOff, cOff, func(strip image.Image) ([]Region, error) {
		called++
		// Single suspect slot sits vertically centered in the strip.
		return []Region{{Text: "8", X: 0.2, Y: 0.35, Width: 0.2, Height: 0.3}}, nil
	})
	if called != 1 {
		t.Fatalf("expected 1 batched OCR refinement call, got %d", called)
	}
	if got := st.Grid()[1][1]; got != "8" {
		t.Fatalf("expected refined cell (1,1) = %q, got %q", "8", got)
	}
}
