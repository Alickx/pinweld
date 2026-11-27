package ocr

import (
	"image"
	"image/draw"
	"strings"
	"testing"
)

func TestVisionQRAndCode128(t *testing.T) {
	qr := strings.Fields(`
.......................
.#######.##..#.###.....
.#.....#....#####.####.
.#.###.#..#.####.#####.
.#.###.#.#..##..#.##...
.#.###.#.#.#..#.#......
.#.....#.#....###.###..
.#######.####....###...
.........#...#..##.....
.###.###..#.###..##.##.
.#..##..####.#...#.###.
.#.#.#.#...#####..#.##.
.#..#.......####..#....
.#..#########.#..#.###.
.......................
.#######.#.#.#.#######.
.#.....#..#....#.....#.
.#.###.#.##.##.#.###.#.
.#.###.#..###..#.###.#.
.#.###.#.#..##.#.###.#.
.#.....#.#..#..#.....#.
.#######.##.##.#######.
.......................`)
	barcode := "..........##.#..###..#.##..###..#...#.##...###...#.##.##....#.#..#...###.##.##...###.#.##.........."
	img := image.NewRGBA(image.Rect(0, 0, 650, 300))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for row, pattern := range qr {
		for col, pixel := range pattern {
			if pixel == '#' {
				at := image.Pt(40+8*col, 45+8*row)
				draw.Draw(img, image.Rectangle{Min: at, Max: at.Add(image.Pt(8, 8))}, image.Black, image.Point{}, draw.Src)
			}
		}
	}
	for col, pixel := range barcode {
		if pixel == '#' {
			pos := 280 + 3*col
			draw.Draw(img, image.Rect(pos, 75, pos+3, 190), image.Black, image.Point{}, draw.Src)
		}
	}
	got, err := AnalyzeContent(img, "en-US", true)
	if err != nil {
		t.Fatal(err)
	}
	decoded := map[string]string{}
	for _, code := range got.Codes {
		decoded[code.Kind] = code.Value
	}
	if decoded["QR"] != "snipaste-p1" || decoded["Code128"] != "12345678" {
		t.Fatalf("unexpected Vision QR/Code128 result: %+v", got.Codes)
	}
	if len(got.CodeRegions) != 2 {
		t.Fatalf("missing code boxes for privacy masking: %+v", got.CodeRegions)
	}
	for _, region := range got.CodeRegions {
		if region.Width <= 0 || region.Height <= 0 || region.Y < 0 || region.Y+region.Height > 1.01 {
			t.Fatalf("invalid normalized code box: %+v", region)
		}
	}
}
