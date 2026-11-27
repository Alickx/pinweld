package ocr

import (
	"context"
	"image"
	"testing"
)

func TestTilesOwnOverlapOnce(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		size := image.Pt(420, 3113)
		at := image.Pt(90, 2603)
		if horizontal {
			size.X, size.Y = size.Y, size.X
			at.X, at.Y = at.Y, at.X
		}
		origin := image.Pt(17, 19)
		img := image.NewRGBA(image.Rectangle{Min: origin, Max: origin.Add(size)})
		code := Code{Kind: "QR", Value: "local-test"}
		calls := 0
		result, err := analyzeTiles(context.Background(), img, "", true, func(tile image.Image, _ string, _ bool) (Result, error) {
			calls++
			bounds := tile.Bounds()
			point := at.Add(origin).Sub(bounds.Min)
			region := Region{Text: "Seam text",
				X: float32(point.X) / float32(bounds.Dx()), Y: float32(point.Y) / float32(bounds.Dy()),
				Width: 32 / float32(bounds.Dx()), Height: 16 / float32(bounds.Dy())}
			return Result{Codes: []Code{code}, Regions: []Region{region}, CodeRegions: []Region{region}}, nil
		})
		if err != nil || calls != 2 || result.Text != "Seam text" || len(result.Regions) != 1 || len(result.Codes) != 1 {
			t.Fatalf("horizontal=%v calls=%d result=%+v err=%v", horizontal, calls, result, err)
		}
		region := result.Regions[0]
		if len(result.CodeRegions) != 1 || result.CodeRegions[0] != region {
			t.Fatalf("wrong stitched code regions: %+v", result.CodeRegions)
		}
		if abs(float64(region.X)*float64(size.X)-float64(at.X)) > 0.01 || abs(float64(region.Y)*float64(size.Y)-float64(at.Y)) > 0.01 {
			t.Fatalf("wrong stitched coordinate: %+v", region)
		}
	}
}
