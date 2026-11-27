package pdf

import (
	"image"
	"runtime"
	"testing"

	"github.com/ebitengine/purego/objc"
	"snipaste/internal/bridge"
)

func TestExportPDFOpensInPDFKit(t *testing.T) {
	data, err := Encode(image.NewRGBA(image.Rect(0, 0, 120, 80)))
	if err != nil {
		t.Fatal(err)
	}
	if err := bridge.Load("PDFKit"); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := bridge.Send(bridge.Class("NSAutoreleasePool"), bridge.Sel("new"))
	defer bridge.Send(pool, bridge.Sel("drain"))
	input := bridge.Data(data)
	defer bridge.Release(input)
	document := bridge.Send1(bridge.Send(bridge.Class("PDFDocument"), bridge.Sel("alloc")), bridge.Sel("initWithData:"), input)
	if document == 0 {
		t.Fatal("PDFKit cannot parse generated PDF")
	}
	defer bridge.Release(document)
	if pages := bridge.SendInt(document, bridge.Sel("pageCount")); pages != 1 {
		t.Fatalf("page count = %d", pages)
	}
	page := objc.ID(document).Send(objc.RegisterName("pageAtIndex:"), 0)
	type size struct{ Width, Height float64 }
	preview := page.Send(objc.RegisterName("thumbnailOfSize:forBox:"), size{Width: 200, Height: 160}, 0)
	if preview == 0 || preview.Send(objc.RegisterName("TIFFRepresentation")) == 0 {
		t.Fatal("PDFKit cannot rasterize its first page")
	}
}
