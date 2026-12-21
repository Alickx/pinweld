//go:build windows && (amd64 || arm64)

package app

import (
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmPenMouseMove             = 0x0200
	wmPenPointerUpdate         = 0x0245
	wmPenPointerDown           = 0x0246
	wmPenPointerUp             = 0x0247
	wmPenPointerCaptureChanged = 0x024C
	wmPenWindowDestroy         = 0x0082 // WM_NCDESTROY
	wmQueryTabletGestures      = 0x02CC

	penFirstButton = 1 << 20 // POINTER_MESSAGE_FLAG_FIRSTBUTTON in HIWORD(wParam)
	penCanceled    = 1 << 31 // POINTER_MESSAGE_FLAG_CANCELED in HIWORD(wParam)
	penHasPressure = 1
	penBarrel      = 1
	penInverted    = 2
	penEraser      = 4

	penMouseSignature      = 0xFF515700
	penMouseSignatureMask  = 0xFFFFFF80 // excludes touch promotion
	disableTabletPressHold = 0x00000001
	disableTabletFlicks    = 0x00010000
	redrawPenClientNow     = 0x0001 | 0x0100 | 0x0040 // RDW_INVALIDATE | RDW_UPDATENOW | RDW_NOCHILDREN
)

type tabletPoint struct{ x, y int32 }

// The Go layouts mirror WinUser.h on Windows x64 and ARM64.
type tabletPointerInfo struct {
	kind, id, frame, flags                 uint32
	device, target                         uintptr
	pixel, himetric, pixelRaw, himetricRaw tabletPoint
	time, history                          uint32
	input                                  int32
	keyStates                              uint32
	performance                            uint64
	buttonChange                           uint32
}

type tabletPenInfo struct {
	pointer                         tabletPointerInfo
	flags, mask, pressure, rotation uint32
	tiltX, tiltY                    int32
}

var (
	tabletUser32            = windows.NewLazySystemDLL("user32.dll")
	tabletComctl32          = windows.NewLazySystemDLL("comctl32.dll")
	tabletFindWindowEx      = tabletUser32.NewProc("FindWindowExW")
	tabletGetPointerPenInfo = tabletUser32.NewProc("GetPointerPenInfo")
	tabletGetPenHistory     = tabletUser32.NewProc("GetPointerPenInfoHistory")
	tabletScreenToClient    = tabletUser32.NewProc("ScreenToClient")
	tabletGetDPIForWindow   = tabletUser32.NewProc("GetDpiForWindow")
	tabletGetMouseExtraInfo = tabletUser32.NewProc("GetMessageExtraInfo")
	tabletRedrawWindow      = tabletUser32.NewProc("RedrawWindow")
	tabletSetSubclass       = tabletComctl32.NewProc("SetWindowSubclass")
	tabletRemoveSubclass    = tabletComctl32.NewProc("RemoveWindowSubclass")
	tabletDefSubclass       = tabletComctl32.NewProc("DefSubclassProc")
	tabletSurfaceClass      = windows.StringToUTF16Ptr("MyGoSurface")
	tabletProcedure         uintptr
	tabletWindows           = map[uintptr]*tabletBinding{} // accessed by the MyGo UI thread
)

type tabletBinding struct {
	overlay    *overlay
	activeID   uint16
	finishedID uint16
	lastSample tabletPointerInfo
	history    [128]tabletPenInfo
	samples    [128]tabletSample
}

func bindTabletInput(o *overlay) func() {
	parent := o.win.NativeHandle()
	if parent == 0 {
		return nil
	}
	hwnd, _, _ := tabletFindWindowEx.Call(parent, 0, uintptr(unsafe.Pointer(tabletSurfaceClass)), 0)
	if hwnd == 0 || tabletWindows[hwnd] != nil {
		return nil
	}
	if tabletProcedure == 0 {
		tabletProcedure = syscall.NewCallback(tabletWindowProc)
	}
	ok, _, _ := tabletSetSubclass.Call(hwnd, tabletProcedure, 1, 0)
	if ok == 0 {
		return nil
	}
	binding := &tabletBinding{overlay: o}
	tabletWindows[hwnd] = binding
	return func() {
		if tabletWindows[hwnd] == binding {
			binding.remove(hwnd)
			o.endTabletInk(false)
		}
	}
}

func (b *tabletBinding) remove(hwnd uintptr) {
	delete(tabletWindows, hwnd)
	tabletRemoveSubclass.Call(hwnd, tabletProcedure, 1)
}

func tabletWindowProc(hwnd, msg, wp, lp, _, _ uintptr) uintptr {
	if b := tabletWindows[hwnd]; b != nil {
		switch msg {
		case wmPenWindowDestroy:
			b.remove(hwnd)
			b.overlay.endTabletInk(false)
		case wmQueryTabletGestures:
			flags, _, _ := tabletDefSubclass.Call(hwnd, msg, wp, lp)
			return flags | disableTabletPressHold | disableTabletFlicks
		case wmPenMouseMove:
			if wp == 0 && b.activeID == 0 && pressureBrush(b.overlay.tool) {
				extra, _, _ := tabletGetMouseExtraInfo.Call()
				if uint32(extra)&penMouseSignatureMask == penMouseSignature {
					scale := tabletWindowScale(hwnd)
					at := pt{X: float32(int16(lp)) * scale, Y: float32(int16(lp>>16)) * scale}
					if b.overlay.trackTabletBrushHover(at) {
						return 0
					}
				}
			}
		default:
			if b.pointerMessage(hwnd, msg, wp) {
				return 0
			}
		}
	}
	value, _, _ := tabletDefSubclass.Call(hwnd, msg, wp, lp)
	return value
}

func (b *tabletBinding) pointerMessage(hwnd, msg, wp uintptr) bool {
	id := uint16(wp)
	switch msg {
	case wmPenPointerDown:
		if b.finishedID == id {
			b.finishedID = 0
		}
		if id == 0 || b.activeID != 0 {
			return false
		}
		samples := b.readSamples(hwnd, id, false)
		if len(samples) == 0 {
			return false
		}
		flags := b.history[0].flags
		erase := flags&(penInverted|penEraser) != 0 ||
			flags&penBarrel != 0 && b.overlay.sess.app.keys().PenBarrelErases
		if !erase && wp&penFirstButton == 0 {
			return false
		}
		if !b.overlay.beginTabletContact(samples[0].at, samples[0].pressure, erase) {
			return false
		}
		b.activeID = id
		if b.overlay.tabletErase != nil {
			b.overlay.win.Invalidate()
		} else if ok, _, _ := tabletRedrawWindow.Call(hwnd, 0, 0, redrawPenClientNow); ok == 0 {
			b.overlay.win.Invalidate()
		}
		return true
	case wmPenPointerUpdate, wmPenPointerUp, wmPenPointerCaptureChanged:
		if id == 0 {
			return false
		}
		if msg == wmPenPointerCaptureChanged && b.finishedID == id {
			b.finishedID = 0
			return true
		}
		if b.activeID != id {
			return false
		}
		switch {
		case wp&penCanceled != 0:
			b.activeID, b.finishedID = 0, id
			b.overlay.endTabletInk(false)
		case msg == wmPenPointerCaptureChanged:
			b.activeID = 0
			b.overlay.endTabletInk(false)
		case msg == wmPenPointerUp:
			b.overlay.moveTabletInk(b.readSamples(hwnd, id, true))
			b.activeID, b.finishedID = 0, id
			b.overlay.endTabletInk(true)
		default:
			b.overlay.moveTabletInk(b.readSamples(hwnd, id, false))
		}
		return true
	default:
		return false
	}
}

func (b *tabletBinding) readSamples(hwnd uintptr, id uint16, lifted bool) []tabletSample {
	ok, _, _ := tabletGetPointerPenInfo.Call(uintptr(id), uintptr(unsafe.Pointer(&b.history[0])))
	if ok == 0 {
		return nil
	}
	var origin tabletPoint
	ok, _, _ = tabletScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
	if ok == 0 {
		return nil
	}
	count := 1
	if b.activeID == 0 {
		b.lastSample = tabletPointerInfo{}
	} else if b.history[0].pointer.history > 1 {
		latest := b.history[0]
		available := uint32(len(b.history))
		if ok, _, _ := tabletGetPenHistory.Call(uintptr(id), uintptr(unsafe.Pointer(&available)), uintptr(unsafe.Pointer(&b.history[0]))); ok != 0 {
			count = min(int(available), len(b.history))
		} else {
			b.history[0] = latest
		}
	}
	return b.orderedSamples(b.history[:count], origin, tabletWindowScale(hwnd), lifted)
}

func tabletWindowScale(hwnd uintptr) float32 {
	dpi, _, _ := tabletGetDPIForWindow.Call(hwnd)
	if dpi == 0 {
		dpi = 96
	}
	return 96 / float32(dpi)
}

// Windows returns coalesced points newest first. Add the full batch to the
// stroke in time order so one invalidate covers all of those points.
func (b *tabletBinding) orderedSamples(history []tabletPenInfo, origin tabletPoint, scale float32, lifted bool) []tabletSample {
	samples := b.samples[:0]
	for i := len(history) - 1; i >= 0; i-- {
		info := history[i]
		stamp := info.pointer.performance
		last := b.lastSample
		if stamp != 0 && (stamp < last.performance || stamp == last.performance && info.pointer.frame == last.frame) {
			continue
		}
		b.lastSample = info.pointer
		pixel := info.pointer.pixel
		var pressure float32
		if info.mask&penHasPressure != 0 && !(lifted && i == 0) {
			pressure = float32(info.pressure) / 1024
		}
		samples = append(samples, tabletSample{at: pt{X: float32(pixel.x+origin.x) * scale,
			Y: float32(pixel.y+origin.y) * scale}, pressure: pressure})
	}
	return samples
}
