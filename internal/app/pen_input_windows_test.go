//go:build windows && (amd64 || arm64)

package app

import (
	"slices"
	"testing"
	"unsafe"
)

func TestTabletCaptureLostRollsBackContact(t *testing.T) {
	for _, erase := range []bool{false, true} {
		canvas := testOverlay(300, 220)
		canvas.sel, canvas.tool = canvas.area(), toolPen
		at := pt{X: 80, Y: 90}
		canvas.annots.list = []annot{{tool: toolPen, data: strokePoints{at}}}
		canvas.annots.selectAt(0)
		if !canvas.beginTabletContact(at, 0.5, erase) {
			t.Fatal("contact rejected")
		}
		binding := tabletBinding{overlay: canvas, activeID: 7}
		if binding.pointerMessage(0, wmPenPointerCaptureChanged, 8) || canvas.sess.tabletInk == nil {
			t.Fatal("another pointer interrupted the contact")
		}
		if !binding.pointerMessage(0, wmPenPointerCaptureChanged, 7) || binding.activeID != 0 ||
			canvas.sess.tabletInk != nil || canvas.tabletErase != nil || canvas.cur != nil || canvas.mode != modeIdle ||
			len(canvas.annots.list) != 1 || canvas.annots.selected() != 0 || canvas.annots.canUndo() {
			t.Fatalf("capture loss failed to roll back contact, erase=%v", erase)
		}
	}
}

func TestTabletNativeInkHistory(t *testing.T) {
	if unsafe.Sizeof(tabletPenInfo{}) != 120 || unsafe.Offsetof(tabletPenInfo{}.pressure) != 104 {
		t.Fatal("incorrect Win32 POINTER_PEN_INFO layout")
	}
	pen := func(at int32, stamp uint64, pressure uint32) tabletPenInfo {
		return tabletPenInfo{pointer: tabletPointerInfo{pixel: tabletPoint{x: at}, performance: stamp}, mask: penHasPressure, pressure: pressure}
	}
	b := tabletBinding{lastSample: tabletPointerInfo{performance: 3}}
	got := b.orderedSamples([]tabletPenInfo{pen(30, 6, 0), pen(24, 5, 768), pen(20, 4, 512), pen(16, 3, 512)},
		tabletPoint{x: -10, y: 20}, 0.5, true)
	want := []tabletSample{{at: pt{X: 5, Y: 10}, pressure: 0.5}, {at: pt{X: 7, Y: 10}, pressure: 0.75}, {at: pt{X: 10, Y: 10}}}
	if !slices.Equal(got, want) {
		t.Fatalf("samples=%v want %v", got, want)
	}
}
