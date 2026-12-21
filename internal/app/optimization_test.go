package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCompactProjectFormatAndLegacyCompat(t *testing.T) {
	base := image.NewRGBA(image.Rect(0, 0, 240, 160))
	for y := 0; y < 160; y++ {
		for x := 0; x < 240; x++ {
			base.SetRGBA(x, y, color.RGBA{R: uint8((x * 7) % 256), G: uint8((y * 11) % 256), B: uint8((x + y) % 256), A: 255})
		}
	}
	patch := image.NewRGBA(image.Rect(0, 0, 48, 32))
	for i := 0; i < len(patch.Pix); i += 4 {
		patch.Pix[i], patch.Pix[i+1], patch.Pix[i+2], patch.Pix[i+3] = 80, 140, 220, 255
	}
	proj := &captureProject{
		base:  base,
		size:  box{W: 120, H: 80},
		scale: 2,
		marks: []annot{
			{tool: toolRect, color: ui.RGB(255, 0, 0), width: 3, from: pt{X: 10, Y: 10}, to: pt{X: 60, Y: 50}, data: cornerRadius(6)},
			{tool: toolMosaic, from: pt{X: 20, Y: 20}, to: pt{X: 68, Y: 52}, data: (mosaicMark{block: 8}).withPixels(patch, true)},
		},
		watermark: &watermarkLayer{Text: "CONFIDENTIAL", Color: defaultWatermarkColor, Size: 20},
	}

	zipData, err := proj.encode()
	if err != nil {
		t.Fatalf("encode failed: %v", err)
	}
	if len(zipData) < 4 || zipData[0] != 'P' || zipData[1] != 'K' {
		t.Fatalf("expected compact ZIP container, got magic %x", zipData[:min(4, len(zipData))])
	}

	// Build equivalent legacy Base64-in-JSON payload and verify compact ZIP is smaller.
	rawBase, err := encodeProjectPixels(base)
	if err != nil {
		t.Fatal(err)
	}
	rawPatch, err := encodeProjectPixels(patch)
	if err != nil {
		t.Fatal(err)
	}
	legacyFile := projectFile{
		Version: 1, Width: 120, Height: 80, Scale: 2, Base: rawBase,
		Marks: []projectMark{
			{Tool: toolRect, Color: ui.RGB(255, 0, 0), Width: 3, From: pt{X: 10, Y: 10}, To: pt{X: 60, Y: 50}, Radius: 6},
			{Tool: toolMosaic, From: pt{X: 20, Y: 20}, To: pt{X: 68, Y: 52}, Block: 8, Effect: rawPatch},
		},
		Watermark: proj.watermark,
	}
	legacyJSON, err := json.Marshal(legacyFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(zipData) >= len(legacyJSON) {
		t.Fatalf("expected compact ZIP (%d B) to be smaller than legacy JSON (%d B)", len(zipData), len(legacyJSON))
	}

	// Both ZIP and legacy JSON must decode to identical pixels and metadata.
	fromZIP, err := decodeProject(zipData)
	if err != nil {
		t.Fatalf("decodeProject(zip) failed: %v", err)
	}
	fromLegacy, err := decodeProject(legacyJSON)
	if err != nil {
		t.Fatalf("decodeProject(legacy) failed: %v", err)
	}
	if !bytes.Equal(fromZIP.base.Pix, base.Pix) || !bytes.Equal(fromLegacy.base.Pix, base.Pix) {
		t.Fatal("decoded base pixels diverged")
	}
	if len(fromZIP.marks) != 2 || len(fromLegacy.marks) != 2 {
		t.Fatalf("marks count mismatch: zip=%d legacy=%d", len(fromZIP.marks), len(fromLegacy.marks))
	}
	if !bytes.Equal(fromZIP.marks[1].mosaic().pixels.Pix, patch.Pix) {
		t.Fatal("decoded effect patch diverged")
	}
}

func TestPaintSoftShadowMatchesReference(t *testing.T) {
	makeBg := func() *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 140, 110))
		for y := 0; y < 110; y++ {
			for x := 0; x < 140; x++ {
				img.SetRGBA(x, y, color.RGBA{R: uint8(180 + x/4), G: uint8(190 + y/4), B: 230, A: 255})
			}
		}
		return img
	}

	shadow := image.Rect(30, 26, 108, 82)
	radius, blur, opacity := 14, 18, 0.35

	// Reference formula (original per-pixel Hypot+Exp implementation).
	ref := makeBg()
	r := min(radius, shadow.Dx()/2, shadow.Dy()/2)
	area := shadow.Inset(-blur).Intersect(ref.Bounds())
	core := shadow.Inset(r)
	sigma := max(float64(blur)/3, 0.5)
	falloff := 2 * sigma * sigma
	alphaMax := math.Min(opacity, 1) * 255
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			dx, dy := max(core.Min.X-x, x-core.Max.X, 0), max(core.Min.Y-y, y-core.Max.Y, 0)
			distance := max(math.Hypot(float64(dx), float64(dy))-float64(r), 0)
			alpha := uint16(alphaMax * math.Exp(-distance*distance/falloff))
			if alpha == 0 {
				continue
			}
			pixel := ref.RGBAAt(x, y)
			factor := 255 - alpha
			ref.SetRGBA(x, y, color.RGBA{
				R: uint8(uint16(pixel.R) * factor / 255),
				G: uint8(uint16(pixel.G) * factor / 255),
				B: uint8(uint16(pixel.B) * factor / 255),
				A: uint8(alpha + uint16(pixel.A)*factor/255),
			})
		}
	}

	got := makeBg()
	paintSoftShadow(got, shadow, radius, blur, opacity)
	if !bytes.Equal(got.Pix, ref.Pix) {
		t.Fatal("optimized paintSoftShadow diverged from reference")
	}
}

func TestFillBackgroundGradientMatchesReference(t *testing.T) {
	grad := [2]color.NRGBA{{R: 30, G: 80, B: 220, A: 255}, {R: 230, G: 110, B: 70, A: 255}}
	got := image.NewRGBA(image.Rect(0, 0, 128, 96))
	fillBackground(got, canvasOptions{gradient: &grad})

	w, h := got.Bounds().Dx()-1, got.Bounds().Dy()-1
	for y := 0; y < 96; y++ {
		for x := 0; x < 128; x++ {
			tv := (float64(x)/float64(w) + float64(y)/float64(h)) / 2
			wantR := uint8(float64(grad[0].R) + (float64(grad[1].R)-float64(grad[0].R))*tv + 0.5)
			wantG := uint8(float64(grad[0].G) + (float64(grad[1].G)-float64(grad[0].G))*tv + 0.5)
			wantB := uint8(float64(grad[0].B) + (float64(grad[1].B)-float64(grad[0].B))*tv + 0.5)
			c := got.RGBAAt(x, y)
			if absInt(int(c.R)-int(wantR)) > 1 || absInt(int(c.G)-int(wantG)) > 1 || absInt(int(c.B)-int(wantB)) > 1 || c.A != 255 {
				t.Fatalf("gradient mismatch at (%d,%d): got=%v want=(%d,%d,%d,255)", x, y, c, wantR, wantG, wantB)
			}
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestGaussianBlur3PassBoxProperties(t *testing.T) {
	// 1. Uniform image must stay identical.
	flat := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for i := 0; i < len(flat.Pix); i += 4 {
		flat.Pix[i], flat.Pix[i+1], flat.Pix[i+2], flat.Pix[i+3] = 42, 123, 211, 255
	}
	outFlat := gaussianBlur(flat, 6)
	if !bytes.Equal(outFlat.Pix, flat.Pix) {
		t.Fatal("gaussianBlur altered uniform image")
	}

	// 2. Step edge should transition smoothly around the boundary.
	edge := image.NewRGBA(image.Rect(0, 0, 80, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 80; x++ {
			v := uint8(20)
			if x >= 40 {
				v = 220
			}
			edge.SetRGBA(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	blurred := gaussianBlur(edge, 6)
	mid := blurred.RGBAAt(40, 20).R
	if mid < 95 || mid > 155 {
		t.Fatalf("expected smooth edge midpoint ~120, got %d", mid)
	}
	if blurred.RGBAAt(35, 20).R >= blurred.RGBAAt(45, 20).R {
		t.Fatal("expected monotonic blur transition across vertical step")
	}

	// 3. Sub-pixel sigma fallback must also work cleanly.
	small := gaussianBlur(edge, 0.6)
	if small.Bounds() != edge.Bounds() {
		t.Fatalf("unexpected bounds for sub-pixel sigma: %v", small.Bounds())
	}
}

func TestAnnotsUndoStackBounded(t *testing.T) {
	var a annots
	for i := 0; i < maxUndoSteps+35; i++ {
		a.add(annot{tool: toolRect, from: pt{X: float32(i)}, to: pt{X: float32(i + 10), Y: 10}})
	}
	if len(a.past) != maxUndoSteps {
		t.Fatalf("len(past) = %d, want %d", len(a.past), maxUndoSteps)
	}
	for i := 0; i < maxUndoSteps; i++ {
		a.undo()
	}
	if a.canUndo() {
		t.Fatal("expected undo stack to be empty after maxUndoSteps undos")
	}
	if len(a.list) != 35 {
		t.Fatalf("remaining list len = %d, want 35", len(a.list))
	}
}

func TestPinStoreLazyLoadWorkspace(t *testing.T) {
	store := &pinStore{dir: t.TempDir()}
	makeImg := func(w, h int, c color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
		}
		return img
	}
	imgA := makeImg(40, 30, color.RGBA{255, 0, 0, 255})
	imgB := makeImg(60, 50, color.RGBA{0, 255, 0, 255})
	imgC := makeImg(80, 20, color.RGBA{0, 0, 255, 255})

	idA, assetA := "AAAAAAAAAAAAAAAAAAAAAAAAAA", "BBBBBBBBBBBBBBBBBBBBBBBBBB"
	idB, assetB := "CCCCCCCCCCCCCCCCCCCCCCCCCC", "DDDDDDDDDDDDDDDDDDDDDDDDDD"
	idC, assetC := "EEEEEEEEEEEEEEEEEEEEEEEEEE", "FFFFFFFFFFFFFFFFFFFFFFFFFF"

	index := pinIndex{
		Version: 1,
		Groups:  []string{defaultPinGroup, "工作"},
		Active:  defaultPinGroup,
		Pins: []pinRecord{
			{ID: idA, Asset: assetA, Group: defaultPinGroup, X: 10, Y: 10, Zoom: 1, Opacity: 1, Hidden: false},
			{ID: idB, Asset: assetB, Group: defaultPinGroup, X: 20, Y: 20, Zoom: 1, Opacity: 1, Hidden: true},
			{ID: idC, Asset: assetC, Group: "工作", X: 30, Y: 30, Zoom: 1, Opacity: 1, Hidden: false},
		},
	}
	if err := store.save(index, map[string]*image.RGBA{assetA: imgA, assetB: imgB, assetC: imgC}); err != nil {
		t.Fatalf("save failed: %v", err)
	}

	_, restored, err := store.loadWorkspace()
	if err != nil {
		t.Fatalf("loadWorkspace failed: %v", err)
	}
	if len(restored) != 3 {
		t.Fatalf("got %d restored pins, want 3", len(restored))
	}
	// Pin A: active group & visible -> eagerly decoded.
	if restored[0].source == nil || restored[0].image == nil || restored[0].size != image.Pt(40, 30) {
		t.Fatalf("visible active pin should be eagerly decoded: %+v", restored[0])
	}
	// Pin B: hidden -> lazy (no RGBA decoded yet, dimensions read from header).
	if restored[1].source != nil || restored[1].image != nil || restored[1].size != image.Pt(60, 50) {
		t.Fatalf("hidden pin should be lazily loaded with header size: %+v", restored[1])
	}
	// Pin C: inactive group -> lazy.
	if restored[2].source != nil || restored[2].image != nil || restored[2].size != image.Pt(80, 20) {
		t.Fatalf("inactive-group pin should be lazily loaded with header size: %+v", restored[2])
	}

	// Verify pixelSize / canAddPin / pinListDetail work cleanly with deferred pins.
	a := &app{pinSpace: newPinWorkspace()}
	for _, item := range restored {
		p := a.newPin(item.record, item.source, item.image, nil)
		p.size = item.size
		if p.img == nil {
			p.deferred = true
		}
	}
	if detail := pinListDetail(a.pins[1]); !strings.HasPrefix(detail, "60 × 50 px") {
		t.Fatalf("unexpected pinListDetail for deferred pin: %q", detail)
	}
	if !a.canAddPin(makeImg(100, 100, color.RGBA{1, 2, 3, 255})) {
		t.Fatal("canAddPin failed with deferred pins")
	}
}

func BenchmarkPaintSoftShadow1080p(b *testing.B) {
	out := image.NewRGBA(image.Rect(0, 0, 2048, 1208))
	shadow := image.Rect(64, 70, 1984, 1150)
	skip := image.Rect(78, 78, 1970, 1130)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		paintSoftShadowMasked(out, shadow, skip, 14, 48, 0.32)
	}
}

func BenchmarkFillBackground1080p(b *testing.B) {
	out := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	grad := [2]color.NRGBA{{R: 32, G: 90, B: 224, A: 255}, {R: 230, G: 112, B: 88, A: 255}}
	opts := canvasOptions{gradient: &grad}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		fillBackground(out, opts)
	}
}

func BenchmarkGaussianBlur600x400Sigma10(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = uint8(i), uint8(i >> 2), uint8(i >> 4), 255
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = gaussianBlur(src, 10)
	}
}
