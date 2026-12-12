//go:build windows && (amd64 || arm64)

package app

import (
	"slices"
	"testing"
	"unsafe"
)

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
