package stitch

import (
	"bytes"
	"errors"
	"image"
	"image/color"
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
