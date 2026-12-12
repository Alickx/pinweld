package stitch

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func viewport(horizontal bool, travel, offset, head, tail, period int) *image.RGBA {
	size := image.Pt(143, travel)
	if horizontal {
		size.X, size.Y = size.Y, size.X
	}
	origin := image.Pt(3, 7)
	img := image.NewRGBA(image.Rectangle{Min: origin, Max: origin.Add(size)})
	for row := range size.Y {
		for col := range size.X {
			along, cross := row, col
			if horizontal {
				along, cross = col, row
			}
			logical := along + offset
			if along < head {
				logical = along + 111111
			} else if along >= travel-tail {
				logical = along - travel + 222222
			} else if period > 0 {
				logical %= period
			}
			value := uint32(logical*94328 + cross*385 + 9)
			value ^= value >> 16
			value *= 0x7feb352d
			value ^= value >> 15
			img.SetRGBA(col+origin.X, row+origin.Y, color.RGBA{R: byte(value), G: byte(value >> 8), B: byte(value >> 16), A: 255})
		}
	}
	return img
}

func TestJoinBothAxesWithFixedEdges(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		builder := New(horizontal)
		for index, offset := range []int{0, 21, 67, 89} {
			frame := viewport(horizontal, 200, offset, 19, 12, 0)
			if appended, err := builder.Add(frame); err != nil || !appended || builder.Frames() != index+1 {
				t.Fatalf("axis horizontal=%v, step %d: appended %v, %v, %d frames", horizontal, offset, appended, err, builder.Frames())
			}
			if appended, err := builder.Add(frame); err != nil || appended {
				t.Fatalf("duplicate frame: appended=%v err=%v", appended, err)
			}
		}
		want, got := viewport(horizontal, 289, 0, 19, 12, 0), builder.Image(0)
		if got.Bounds().Size() != want.Bounds().Size() || !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("horizontal=%v: produced %v, expected %v and identical pixels", horizontal, got.Bounds().Size(), want.Bounds().Size())
		}
		preview := builder.Image(80)
		if max(preview.Bounds().Dx(), preview.Bounds().Dy()) != 80 || preview.RGBAAt(0, 0).A != 255 {
			t.Fatalf("incomplete preview: %v", preview.Bounds())
		}
	}
}

func TestRejectBadMotionWithoutCorruptingLastFrame(t *testing.T) {
	b := New(false)
	_, _ = b.Add(viewport(false, 200, 30, 8, 9, 0))
	for _, offset := range []int{0, 700} {
		if appended, err := b.Add(viewport(false, 200, offset, 8, 9, 0)); appended || !errors.Is(err, ErrOverlap) {
			t.Fatalf("offset %d: appended=%v err=%v", offset, appended, err)
		}
	}
	if appended, err := b.Add(viewport(false, 202, 45, 8, 9, 0)); appended || !errors.Is(err, ErrSize) {
		t.Fatalf("resized viewport: appended=%v err=%v", appended, err)
	}
	if appended, err := b.Add(viewport(false, 200, 65, 8, 9, 0)); !appended || err != nil || b.Size().Y != 235 {
		t.Fatalf("valid continuation: appended=%v err=%v size=%v", appended, err, b.Size())
	}
	b.length = MaxDimension
	if appended, err := b.Add(viewport(false, 200, 78, 8, 9, 0)); appended || !errors.Is(err, ErrLimit) {
		t.Fatalf("limit: appended=%v err=%v", appended, err)
	}
}

func TestRepeatedPatternRejectsAmbiguousOverlap(t *testing.T) {
	b := New(false)
	_, _ = b.Add(viewport(false, 200, 0, 0, 0, 17))
	if appended, err := b.Add(viewport(false, 200, 8, 0, 0, 17)); appended || !errors.Is(err, ErrOverlap) {
		t.Fatalf("repeated pattern: appended=%v err=%v", appended, err)
	}
}

func TestStitchSparsePageWithoutTreatingMarginsAsFixed(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		page := sparsePage(horizontal, 321, image.Pt(140, 150), image.Pt(208, 220), image.Pt(293, 307))
		assertStitchedPage(t, horizontal, page, 200, 85, 121)
	}
}

func TestStitchForwardDespiteShortReverseMatch(t *testing.T) {
	page := sparsePage(false, 260, image.Pt(30, 47), image.Pt(100, 160))
	for row := range 100 {
		copy(page.Pix[(row+160)*page.Stride:], page.Pix[row*page.Stride:(row+1)*page.Stride])
	}
	assertStitchedPage(t, false, page, 200, 60)
}

func TestJoinContentBesideFixedPane(t *testing.T) {
	const length, head, tail, pane = 200, 19, 12, 47
	for _, horizontal := range []bool{false, true} {
		fixed := viewport(horizontal, length, 4000, 0, 0, 0)
		frame := func(offset int) *image.RGBA {
			img := viewport(horizontal, length, offset, head, tail, 0)
			region := img.Bounds()
			if horizontal {
				region.Max.Y = region.Min.Y + pane
			} else {
				region.Max.X = region.Min.X + pane
			}
			draw.Draw(img, region, fixed, fixed.Bounds().Min, draw.Src)
			return img
		}
		b := New(horizontal)
		for _, offset := range []int{0, 31, 700, 0, 72, 104} {
			appended, err := b.Add(frame(offset))
			switch {
			case offset == 700 || offset == 0 && b.Frames() > 1:
				if appended || !errors.Is(err, ErrOverlap) {
					t.Fatalf("horizontal=%v offset=%d: accepted a gap or reverse step: %v, %v", horizontal, offset, appended, err)
				}
			case !appended || err != nil:
				t.Fatalf("horizontal=%v offset=%d: content rejected: %v, %v", horizontal, offset, appended, err)
			}
		}
		want := viewport(horizontal, length+104, 0, head, tail, 0)
		got := b.Image(0)
		if got.Bounds().Size() != want.Bounds().Size() {
			t.Fatalf("horizontal=%v: got %v, want %v", horizontal, got.Bounds().Size(), want.Bounds().Size())
		}
		for y := range got.Bounds().Dy() {
			for x := range got.Bounds().Dx() {
				if horizontal && y < pane || !horizontal && x < pane {
					continue
				}
				if got.RGBAAt(x, y) != want.RGBAAt(x+want.Bounds().Min.X, y+want.Bounds().Min.Y) {
					t.Fatalf("horizontal=%v: content lost or repeated at (%d, %d)", horizontal, x, y)
				}
			}
		}
	}
}

func TestJoinWhenStickyHeaderAppearsAfterFirstStep(t *testing.T) {
	for _, horizontal := range []bool{false, true} {
		b := New(horizontal)
		for _, offset := range []int{0, 70, 139, 208} {
			head := 0
			if offset >= 139 {
				head = 64
			}
			if appended, err := b.Add(viewport(horizontal, 300, offset, head, 0, 0)); !appended || err != nil {
				t.Fatalf("horizontal=%v offset=%d: appended=%v, %v", horizontal, offset, appended, err)
			}
		}
		want, got := viewport(horizontal, 508, 0, 0, 0, 0), b.Image(0)
		if got.Bounds().Size() != want.Bounds().Size() || !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("horizontal=%v: late header changed the stitched page", horizontal)
		}
	}
}

func TestJoinWhenDownloadBarFadesInAtTrailingEdge(t *testing.T) {
	const length, footer = 300, 46
	for _, horizontal := range []bool{false, true} {
		b := New(horizontal)
		var last *image.RGBA
		for _, offset := range []int{0, 96, 192, 266, 287} {
			last = viewport(horizontal, length, offset, 0, 0, 0)
			if offset != 0 {
				r := last.Bounds()
				if horizontal {
					r.Min.X = r.Max.X - footer
				} else {
					r.Min.Y = r.Max.Y - footer
				}
				// Its backing changes with the article underneath it. It is
				// neither a moving row nor an exact stationary edge.
				draw.Draw(last, r, image.NewUniform(color.NRGBA{50, 100, 210, 205}), image.Point{}, draw.Over)
			}
			if appended, err := b.Add(last); err != nil || !appended {
				t.Fatalf("horizontal=%v offset=%d: appended=%v err=%v", horizontal, offset, appended, err)
			}
		}
		want := viewport(horizontal, length+287, 0, 0, 0, 0)
		end := want.Bounds()
		if horizontal {
			end.Min.X = end.Max.X - length
		} else {
			end.Min.Y = end.Max.Y - length
		}
		draw.Draw(want, end, last, last.Bounds().Min, draw.Src)
		if got := b.Image(0); got.Bounds().Size() != want.Bounds().Size() || !bytes.Equal(got.Pix, want.Pix) {
			t.Fatalf("horizontal=%v: missing content or duplicate floating bar", horizontal)
		}
	}
}

func sparsePage(horizontal bool, length int, bands ...image.Point) *image.RGBA {
	page := viewport(horizontal, length, 0, 0, 0, 0)
	white := color.RGBA{255, 255, 255, 255}
	for y := page.Bounds().Min.Y; y < page.Bounds().Max.Y; y++ {
		for x := page.Bounds().Min.X; x < page.Bounds().Max.X; x++ {
			along := y - page.Bounds().Min.Y
			if horizontal {
				along = x - page.Bounds().Min.X
			}
			keep := false
			for _, band := range bands {
				keep = keep || band.X <= along && along < band.Y
			}
			if !keep {
				page.SetRGBA(x, y, white)
			}
		}
	}
	return page
}

func assertStitchedPage(t *testing.T, horizontal bool, page *image.RGBA, length int, offsets ...int) {
	t.Helper()
	b := New(horizontal)
	for _, offset := range append([]int{0}, offsets...) {
		frame := page.Bounds()
		if horizontal {
			frame.Min.X += offset
			frame.Max.X = frame.Min.X + length
		} else {
			frame.Min.Y += offset
			frame.Max.Y = frame.Min.Y + length
		}
		if appended, err := b.Add(page.SubImage(frame).(*image.RGBA)); !appended || err != nil {
			t.Fatalf("horizontal=%v offset=%d: appended=%v err=%v", horizontal, offset, appended, err)
		}
	}
	got := b.Image(0)
	if got.Bounds().Size() != page.Bounds().Size() || !bytes.Equal(got.Pix, page.Pix) {
		t.Fatalf("horizontal=%v: got %v, want %v and identical pixels", horizontal, got.Bounds().Size(), page.Bounds().Size())
	}
}

func uniqueWideCanvas(width, height int) *image.RGBA {
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		// Unique non-periodic pattern per row so overlap matching is unambiguous.
		rowSeed := uint32(y+1) * 2654435761
		for x := 0; x < width; x++ {
			v := rowSeed ^ (uint32(x+1) * 2246822519)
			v ^= v >> 13
			v *= 3266489917
			v ^= v >> 16
			canvas.SetRGBA(x, y, color.RGBA{
				R: uint8(v),
				G: uint8(v >> 8),
				B: uint8(v >> 16),
				A: 255,
			})
		}
	}
	return canvas
}

func TestBuilderPreviewCacheWideFrames(t *testing.T) {
	const width, height, step = 1200, 300, 120
	canvas := uniqueWideCanvas(width, height+step*4)
	b := New(false)
	for i := 0; i < 5; i++ {
		frame := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(frame, frame.Bounds(), canvas, image.Pt(0, i*step), draw.Src)
		if ok, err := b.Add(frame); !ok || err != nil {
			t.Fatalf("Add frame %d: ok=%v err=%v", i, ok, err)
		}
	}
	if len(b.previewStrips) != len(b.strips) || len(b.previewStrips) == 0 {
		t.Fatalf("expected preview strip cache populated: strips=%d preview=%d", len(b.strips), len(b.previewStrips))
	}
	preview := b.Image(650)
	if preview == nil || max(preview.Bounds().Dx(), preview.Bounds().Dy()) > 650 {
		t.Fatalf("unexpected preview bounds: %v", preview.Bounds())
	}
	full := b.Image(0)
	if full.Bounds().Size() != image.Pt(width, height+step*4) {
		t.Fatalf("unexpected full image size: got %v want %v", full.Bounds().Size(), image.Pt(width, height+step*4))
	}
}

func BenchmarkBuilderPreviewWide(b *testing.B) {
	const width, height, step = 1600, 600, 240
	canvas := uniqueWideCanvas(width, height+step*10)
	builder := New(false)
	for i := 0; i < 11; i++ {
		frame := image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(frame, frame.Bounds(), canvas, image.Pt(0, i*step), draw.Src)
		if ok, err := builder.Add(frame); !ok || err != nil {
			b.Fatalf("Add %d: %v %v", i, ok, err)
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = builder.Image(650)
	}
}
