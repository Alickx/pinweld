//go:build windows

package screen

import (
	"fmt"
	"image"
	"math"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"

	winsys "golang.org/x/sys/windows"
)

var (
	user32   = winsys.NewLazySystemDLL("user32.dll")
	gdi32    = winsys.NewLazySystemDLL("gdi32.dll")
	shcore   = winsys.NewLazySystemDLL("shcore.dll")
	dwmapi   = winsys.NewLazySystemDLL("dwmapi.dll")
	kernel32 = winsys.NewLazySystemDLL("kernel32.dll")

	procEnumDisplayMonitors      = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procGetDpiForSystem          = user32.NewProc("GetDpiForSystem")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsIconic                 = user32.NewProc("IsIconic")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
	procGetAncestor              = user32.NewProc("GetAncestor")
	procGetCursorInfo            = user32.NewProc("GetCursorInfo")
	procGetIconInfo              = user32.NewProc("GetIconInfo")
	procDrawIconEx               = user32.NewProc("DrawIconEx")
	procSetCursorPos             = user32.NewProc("SetCursorPos")
	procPrintWindow              = user32.NewProc("PrintWindow")
	procIsWindow                 = user32.NewProc("IsWindow")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDeviceCaps          = gdi32.NewProc("GetDeviceCaps")
	procGdiFlush               = gdi32.NewProc("GdiFlush")

	procGetDpiForMonitor     = shcore.NewProc("GetDpiForMonitor")
	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")

	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
)

const (
	monitorInfoPrimary = 1
	mdtEffectiveDPI    = 0
	logPixelsX         = 88

	biRGB        = 0
	dibRGBColors = 0
	srccopy      = 0x00CC0020
	captureBlt   = 0x40000000

	cursorShowing = 0x00000001
	diNormal      = 0x0003

	dwmwaExtendedFrameBounds = 9
	dwmwaCloaked             = 14

	wsExToolWindow = 0x00000080
	wsExLayered    = 0x00080000
	gwlExStyle     = -20
	gaRoot         = 2

	pwRenderFullContent = 0x00000002

	processQueryLimitedInformation = 0x1000
)

type winRect struct{ Left, Top, Right, Bottom int32 }

type winPoint struct{ X, Y int32 }

type monitorInfoEx struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
	Device  [32]uint16
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

type cursorInfo struct {
	Size      uint32
	Flags     uint32
	HCursor   uintptr
	ScreenPos winPoint
}

type iconInfo struct {
	IsIcon   int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

var (
	enumMonitorsMu   sync.Mutex
	enumMonitorsSink func(hMonitor uintptr)
	enumMonitorsCB   = syscall.NewCallback(func(hMonitor, hdc, lprc, dwData uintptr) uintptr {
		if enumMonitorsSink != nil {
			enumMonitorsSink(hMonitor)
		}
		return 1
	})

	enumWindowsMu   sync.Mutex
	enumWindowsSink func(hwnd uintptr)
	enumWindowsCB   = syscall.NewCallback(func(hwnd, lparam uintptr) uintptr {
		if enumWindowsSink != nil {
			enumWindowsSink(hwnd)
		}
		return 1
	})
)

// HideDesktopIconsSupported reports whether hiding desktop icons during capture
// is supported on this platform.
func HideDesktopIconsSupported() bool { return false }

// Authorized reports whether the app may record the screen. Windows does not
// require a separate screen-recording permission grant.
func Authorized() bool { return true }

// Displays returns the active displays, with the primary display first.
func Displays() ([]Display, error) {
	space, err := currentDIPSpace()
	if err != nil {
		return nil, err
	}
	return displaysFromSpace(space), nil
}

func displaysFromSpace(space dipSpace) []Display {
	out := make([]Display, 0, len(space.monitors))
	for i, m := range space.monitors {
		dipBounds := space.displayDIP(i)
		if dipBounds.Dx() <= 0 || dipBounds.Dy() <= 0 {
			continue
		}
		scale := float64(m.dpi) / 96.0
		if scale <= 0 {
			scale = 1
		}
		out = append(out, Display{
			ID:      m.id,
			Bounds:  dipBounds,
			Scale:   scale,
			Primary: m.primary,
		})
	}
	for i, d := range out {
		if d.Primary && i != 0 {
			out[0], out[i] = out[i], out[0]
			break
		}
	}
	return out
}

func currentDIPSpace() (dipSpace, error) {
	monitors := enumDipMonitors()
	if len(monitors) == 0 {
		return dipSpace{}, fmt.Errorf("screen: no active display")
	}
	return newDIPSpace(monitors, systemDPI()), nil
}

func enumDipMonitors() []dipMonitor {
	enumMonitorsMu.Lock()
	defer enumMonitorsMu.Unlock()

	var monitors []dipMonitor
	enumMonitorsSink = func(hMonitor uintptr) {
		var info monitorInfoEx
		info.Size = uint32(unsafe.Sizeof(info))
		if r, _, _ := procGetMonitorInfoW.Call(hMonitor, uintptr(unsafe.Pointer(&info))); r == 0 {
			return
		}
		bounds := image.Rect(int(info.Monitor.Left), int(info.Monitor.Top), int(info.Monitor.Right), int(info.Monitor.Bottom))
		if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
			return
		}
		monitors = append(monitors, dipMonitor{
			id:      uint32(hMonitor),
			bounds:  bounds,
			dpi:     monitorDPI(hMonitor),
			primary: info.Flags&monitorInfoPrimary != 0,
		})
	}
	defer func() { enumMonitorsSink = nil }()
	procEnumDisplayMonitors.Call(0, 0, enumMonitorsCB, 0)
	return monitors
}

func monitorDPI(hMonitor uintptr) int {
	if procGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		if r, _, _ := procGetDpiForMonitor.Call(hMonitor, mdtEffectiveDPI, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx > 0 {
			return int(dx)
		}
	}
	return systemDPI()
}

func systemDPI() int {
	if procGetDpiForSystem.Find() == nil {
		if r, _, _ := procGetDpiForSystem.Call(); r > 0 {
			return int(r)
		}
	}
	hdc, _, _ := procGetDC.Call(0)
	if hdc != 0 {
		defer procReleaseDC.Call(0, hdc)
		if dpi, _, _ := procGetDeviceCaps.Call(hdc, logPixelsX); dpi > 0 {
			return int(dpi)
		}
	}
	return 96
}

// Capture returns the pixels of a single display.
func Capture(d Display) (*image.RGBA, error) {
	shot, err := CaptureDisplay(d.ID, Options{})
	if err != nil {
		return nil, err
	}
	return shot.Image, nil
}

// CaptureAll captures every active display, with the primary display first.
func CaptureAll(options Options) ([]Shot, error) {
	space, err := currentDIPSpace()
	if err != nil {
		return nil, err
	}
	displays := displaysFromSpace(space)
	if len(displays) == 0 {
		return nil, fmt.Errorf("screen: no active display")
	}
	byID := make(map[uint32]dipMonitor, len(space.monitors))
	for _, m := range space.monitors {
		byID[m.id] = m
	}
	shots := make([]Shot, 0, len(displays))
	for _, d := range displays {
		m, ok := byID[d.ID]
		if !ok {
			continue
		}
		img, err := captureRect(m.bounds, options.IncludeCursor)
		if err != nil {
			return nil, err
		}
		if d.Bounds.Dx() > 0 {
			d.Scale = float64(img.Bounds().Dx()) / float64(d.Bounds.Dx())
		}
		shots = append(shots, Shot{Display: d, Image: img})
	}
	if len(shots) == 0 {
		return nil, fmt.Errorf("screen: no active display")
	}
	return shots, nil
}

// CaptureDisplay captures the display identified by id.
func CaptureDisplay(id uint32, options Options) (Shot, error) {
	return CaptureDisplayRegion(id, image.Rectangle{}, options)
}

// CaptureDisplayRegion captures either the full display (when localPixels is
// empty) or only the display-local physical pixel rectangle via direct BitBlt.
func CaptureDisplayRegion(id uint32, localPixels image.Rectangle, options Options) (Shot, error) {
	space, err := currentDIPSpace()
	if err != nil {
		return Shot{}, err
	}
	for i, m := range space.monitors {
		if m.id != id {
			continue
		}
		dipBounds := space.displayDIP(i)
		target := m.bounds
		if !localPixels.Empty() {
			target = localPixels.Add(m.bounds.Min).Intersect(m.bounds)
			if target.Empty() {
				return Shot{}, fmt.Errorf("screen: invalid capture region %v", localPixels)
			}
		}
		img, err := captureRect(target, options.IncludeCursor)
		if err != nil {
			return Shot{}, err
		}
		scale := float64(m.dpi) / 96.0
		if dipBounds.Dx() > 0 {
			scale = float64(m.bounds.Dx()) / float64(dipBounds.Dx())
		}
		return Shot{
			Display: Display{
				ID:      m.id,
				Bounds:  dipBounds,
				Scale:   scale,
				Primary: m.primary,
			},
			Image: img,
		}, nil
	}
	return Shot{}, fmt.Errorf("所选显示器已断开")
}

// captureRect captures a physical-pixel rectangle from the desktop via GDI BitBlt.
func captureRect(px image.Rectangle, includeCursor bool) (*image.RGBA, error) {
	w, h := px.Dx(), px.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("screen: invalid capture size %dx%d", w, h)
	}
	screenDC, _, err := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("screen: GetDC failed: %w", err)
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, err := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("screen: CreateCompatibleDC failed: %w", err)
	}
	defer procDeleteDC.Call(memDC)

	var bi bitmapInfo
	bi.Header = bitmapInfoHeader{
		Size:        uint32(unsafe.Sizeof(bi.Header)),
		Width:       int32(w),
		Height:      -int32(h), // top-down DIB
		Planes:      1,
		BitCount:    32,
		Compression: biRGB,
	}
	var bits unsafe.Pointer
	hbm, _, err := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		return nil, fmt.Errorf("screen: CreateDIBSection failed: %w", err)
	}
	defer procDeleteObject.Call(hbm)

	prev, _, _ := procSelectObject.Call(memDC, hbm)
	if prev != 0 {
		defer procSelectObject.Call(memDC, prev)
	}

	ok, _, err := procBitBlt.Call(
		memDC, 0, 0, uintptr(w), uintptr(h),
		screenDC, uintptr(px.Min.X), uintptr(px.Min.Y),
		srccopy|captureBlt,
	)
	if ok == 0 {
		return nil, fmt.Errorf("screen: BitBlt failed: %w", err)
	}

	if includeCursor {
		drawCursorOnDC(memDC, px)
	}
	procGdiFlush.Call()

	buf := unsafe.Slice((*byte)(bits), w*h*4)
	return bgraToRGBA(buf, w, h), nil
}

func drawCursorOnDC(dc uintptr, origin image.Rectangle) {
	var ci cursorInfo
	ci.Size = uint32(unsafe.Sizeof(ci))
	if r, _, _ := procGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r == 0 {
		return
	}
	if ci.Flags&cursorShowing == 0 || ci.HCursor == 0 {
		return
	}
	var ii iconInfo
	if r, _, _ := procGetIconInfo.Call(ci.HCursor, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return
	}
	if ii.HbmMask != 0 {
		procDeleteObject.Call(ii.HbmMask)
	}
	if ii.HbmColor != 0 {
		procDeleteObject.Call(ii.HbmColor)
	}
	x := int(ci.ScreenPos.X) - int(ii.XHotspot) - origin.Min.X
	y := int(ci.ScreenPos.Y) - int(ii.YHotspot) - origin.Min.Y
	if x > origin.Dx() || y > origin.Dy() || x < -128 || y < -128 {
		return
	}
	procDrawIconEx.Call(dc, uintptr(x), uintptr(y), ci.HCursor, 0, 0, 0, 0, diNormal)
}

// CaptureWindow captures a single window's image and returns its RGBA pixels
// along with the display scale factor.
func CaptureWindow(window Window, cursor bool) (*image.RGBA, float64, error) {
	hwnd := uintptr(window.ID)
	if hwnd == 0 {
		return nil, 0, fmt.Errorf("screen: invalid window handle")
	}
	if r, _, _ := procIsWindow.Call(hwnd); r == 0 {
		return nil, 0, fmt.Errorf("所选窗口已关闭")
	}
	fullRect, ok := rawWindowRect(hwnd)
	if !ok || fullRect.Empty() {
		return nil, 0, fmt.Errorf("无法获取窗口区域")
	}
	visibleRect := visibleWindowRect(hwnd, fullRect)
	dpi := windowDPI(hwnd)
	scale := float64(dpi) / 96.0
	if scale <= 0 {
		scale = 1
	}

	if img, ok := captureWindowPrint(hwnd, fullRect, visibleRect, cursor); ok {
		return img, scale, nil
	}
	img, err := captureRect(visibleRect, cursor)
	if err != nil {
		return nil, 0, err
	}
	return img, scale, nil
}

func captureWindowPrint(hwnd uintptr, fullRect, visibleRect image.Rectangle, includeCursor bool) (*image.RGBA, bool) {
	w, h := fullRect.Dx(), fullRect.Dy()
	if w <= 0 || h <= 0 {
		return nil, false
	}
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, false
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, false
	}
	defer procDeleteDC.Call(memDC)

	var bi bitmapInfo
	bi.Header = bitmapInfoHeader{
		Size:        uint32(unsafe.Sizeof(bi.Header)),
		Width:       int32(w),
		Height:      -int32(h),
		Planes:      1,
		BitCount:    32,
		Compression: biRGB,
	}
	var bits unsafe.Pointer
	hbm, _, _ := procCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), dibRGBColors, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbm == 0 || bits == nil {
		return nil, false
	}
	defer procDeleteObject.Call(hbm)

	prev, _, _ := procSelectObject.Call(memDC, hbm)
	if prev != 0 {
		defer procSelectObject.Call(memDC, prev)
	}

	ok, _, _ := procPrintWindow.Call(hwnd, memDC, pwRenderFullContent)
	if ok == 0 {
		return nil, false
	}
	if includeCursor {
		drawCursorOnDC(memDC, fullRect)
	}
	procGdiFlush.Call()

	buf := unsafe.Slice((*byte)(bits), w*h*4)
	full := bgraToRGBA(buf, w, h)
	crop := visibleRect.Sub(fullRect.Min).Intersect(full.Bounds())
	if crop.Empty() {
		return full, true
	}
	if crop == full.Bounds() {
		return full, true
	}
	out := image.NewRGBA(image.Rect(0, 0, crop.Dx(), crop.Dy()))
	for y := 0; y < crop.Dy(); y++ {
		srcOff := full.PixOffset(crop.Min.X, crop.Min.Y+y)
		dstOff := out.PixOffset(0, y)
		copy(out.Pix[dstOff:dstOff+crop.Dx()*4], full.Pix[srcOff:srcOff+crop.Dx()*4])
	}
	return out, true
}

func WindowID(nativeWindow uintptr) uint32 {
	if nativeWindow == 0 {
		return 0
	}
	return uint32(nativeWindow)
}

func WarpCursor(x, y float64) bool {
	space, err := currentDIPSpace()
	if err != nil {
		r, _, _ := procSetCursorPos.Call(uintptr(int32(math.Round(x))), uintptr(int32(math.Round(y))))
		return r != 0
	}
	pt := space.pointToPixels(int(math.Round(x)), int(math.Round(y)))
	r, _, _ := procSetCursorPos.Call(uintptr(int32(pt.X)), uintptr(int32(pt.Y)))
	return r != 0
}

// windows lists visible top-level windows on screen in Z-order (topmost first),
// with bounds converted into mygo's DIP coordinate space.
func windows() ([]Window, error) {
	space, err := currentDIPSpace()
	if err != nil {
		return nil, err
	}

	enumWindowsMu.Lock()
	defer enumWindowsMu.Unlock()

	var out []Window
	ownerCache := make(map[int]string)

	enumWindowsSink = func(hwnd uintptr) {
		if !isCapturableWindow(hwnd) {
			return
		}
		fullRect, ok := rawWindowRect(hwnd)
		if !ok {
			return
		}
		pxRect := visibleWindowRect(hwnd, fullRect)
		if pxRect.Dx() <= 1 || pxRect.Dy() <= 1 {
			return
		}
		dipRect := space.rectToDIP(pxRect)
		if dipRect.Dx() <= 1 || dipRect.Dy() <= 1 {
			return
		}
		var pid uint32
		procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			return
		}
		owner, cached := ownerCache[int(pid)]
		if !cached {
			owner = processName(pid)
			ownerCache[int(pid)] = owner
		}
		out = append(out, Window{
			ID:     uint32(hwnd),
			PID:    int(pid),
			Owner:  owner,
			Title:  windowTitle(hwnd),
			Bounds: dipRect,
			Layer:  0,
			Alpha:  1,
		})
	}
	defer func() { enumWindowsSink = nil }()
	procEnumWindows.Call(enumWindowsCB, 0)
	return out, nil
}

func isCapturableWindow(hwnd uintptr) bool {
	if r, _, _ := procIsWindowVisible.Call(hwnd); r == 0 {
		return false
	}
	if r, _, _ := procIsIconic.Call(hwnd); r != 0 {
		return false
	}
	if root, _, _ := procGetAncestor.Call(hwnd, gaRoot); root != 0 && root != hwnd {
		return false
	}
	exStyle := windowExStyle(hwnd)
	if exStyle&wsExToolWindow != 0 {
		return false
	}
	if isWindowCloaked(hwnd) {
		return false
	}
	return true
}

func windowExStyle(hwnd uintptr) uintptr {
	idx := gwlExStyle
	r, _, _ := procGetWindowLongPtrW.Call(hwnd, uintptr(idx))
	return r
}

func isWindowCloaked(hwnd uintptr) bool {
	if procDwmGetWindowAttribute.Find() != nil {
		return false
	}
	var cloaked uint32
	hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaCloaked, uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked))
	return hr == 0 && cloaked != 0
}

func rawWindowRect(hwnd uintptr) (image.Rectangle, bool) {
	var r winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return image.Rectangle{}, false
	}
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)), true
}

func visibleWindowRect(hwnd uintptr, fallback image.Rectangle) image.Rectangle {
	if procDwmGetWindowAttribute.Find() == nil {
		var r winRect
		if hr, _, _ := procDwmGetWindowAttribute.Call(hwnd, dwmwaExtendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); hr == 0 {
			ext := image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
			if ext.Dx() > 0 && ext.Dy() > 0 {
				return ext
			}
		}
	}
	return fallback
}

func windowDPI(hwnd uintptr) int {
	if procGetDpiForWindow.Find() == nil {
		if r, _, _ := procGetDpiForWindow.Call(hwnd); r > 0 {
			return int(r)
		}
	}
	return systemDPI()
}

func windowTitle(hwnd uintptr) string {
	n, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	got, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if got == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:got])
}

func processName(pid uint32) string {
	h, err := winsys.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil || h == 0 {
		return ""
	}
	defer winsys.CloseHandle(h)

	buf := make([]uint16, winsys.MAX_PATH)
	size := uint32(len(buf))
	if r, _, _ := procQueryFullProcessImageNameW.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r == 0 || size == 0 {
		return ""
	}
	base := filepath.Base(syscall.UTF16ToString(buf[:size]))
	ext := filepath.Ext(base)
	return base[:len(base)-len(ext)]
}

// frontmostPID returns the process ID of the foreground window.
func frontmostPID() int {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return int(pid)
}
