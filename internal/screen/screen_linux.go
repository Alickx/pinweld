//go:build linux && !android

package screen

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// HideDesktopIconsSupported reports whether hiding desktop icons during capture
// is supported on this platform.
func HideDesktopIconsSupported() bool { return false }

// Authorized reports whether the app may record the screen. On Linux X11 no
// separate permission grant is required, and Wayland handles consent per-shot.
func Authorized() bool { return true }

// x11Image matches X11's XImage struct layout on 64-bit Linux (LP64).
type x11Image struct {
	Width, Height  int32
	XOffset, Format int32
	Data           unsafe.Pointer
	ByteOrder      int32
	BitmapUnit     int32
	BitmapBitOrder int32
	BitmapPad      int32
	Depth          int32
	BytesPerLine   int32
	BitsPerPixel   int32
	RedMask        uint64
	GreenMask      uint64
	BlueMask       uint64
	ObData         uintptr
}

// x11WindowAttributes matches XWindowAttributes on 64-bit Linux (LP64).
type x11WindowAttributes struct {
	X, Y                int32
	Width, Height       int32
	BorderWidth, Depth  int32
	Visual              uintptr
	Root                uint64
	Class               int32
	BitGravity          int32
	WinGravity          int32
	BackingStore        int32
	BackingPlanes       uint64
	BackingPixel        uint64
	SaveUnder           int32
	Colormap            uint64
	MapInstalled        int32
	MapState            int32
	AllEventMasks       int64
	YourEventMask       int64
	DoNotPropagateMask  int64
	OverrideRedirect    int32
	Screen              uintptr
}

// xrrMonitorInfo matches XRRMonitorInfo on 64-bit Linux (LP64).
type xrrMonitorInfo struct {
	Name      uint64
	Primary   int32
	Automatic int32
	NOutput   int32
	X         int32
	Y         int32
	Width     int32
	Height    int32
	MWidth    int32
	MHeight   int32
}

type gdkRect struct {
	X, Y, Width, Height int32
}

const (
	x11ZPixmap       = 2
	x11AllPlanes     = ^uint64(0)
	x11IsViewable    = 2
	x11AnyProperty   = 0
	x11Success       = 0
	x11WindowNone    = 0
)

var (
	linuxScreenOnce sync.Once
	linuxScreenErr  error
	x11Mu           sync.Mutex

	xlib struct {
		openDisplay         func(name *byte) uintptr
		closeDisplay        func(dpy uintptr) int32
		defaultScreen       func(dpy uintptr) int32
		defaultRootWindow   func(dpy uintptr) uint64
		displayWidth        func(dpy uintptr, scr int32) int32
		displayHeight       func(dpy uintptr, scr int32) int32
		getImage            func(dpy uintptr, drawable uint64, x, y int32, width, height uint32, planeMask uint64, format int32) *x11Image
		destroyImage        func(img *x11Image) int32
		internAtom          func(dpy uintptr, name *byte, onlyIfExists int32) uint64
		getWindowProperty   func(dpy uintptr, w uint64, prop uint64, longOffset, longLength int64, del int32, reqType uint64, actualType *uint64, actualFormat *int32, nitems *uint64, bytesAfter *uint64, propReturn *unsafe.Pointer) int32
		free                func(data unsafe.Pointer) int32
		getWindowAttributes func(dpy uintptr, w uint64, attrs *x11WindowAttributes) int32
		translateCoords     func(dpy uintptr, src, dst uint64, srcX, srcY int32, dstX, dstY *int32, child *uint64) int32
		warpPointer         func(dpy uintptr, src, dst uint64, srcX, srcY int32, srcW, srcH uint32, dstX, dstY int32) int32
		flush               func(dpy uintptr) int32
		setErrorHandler     func(handler uintptr) uintptr
	}

	xrandr struct {
		ok           bool
		getMonitors  func(dpy uintptr, window uint64, getActive int32, nmonitors *int32) *xrrMonitorInfo
		freeMonitors func(monitors *xrrMonitorInfo)
	}

	gdk struct {
		ok                bool
		displayGetDefault func() uintptr
		getNMonitors      func(dpy uintptr) int32
		getMonitor        func(dpy uintptr, num int32) uintptr
		getPrimaryMonitor func(dpy uintptr) uintptr
		getGeometry       func(mon uintptr, rect *gdkRect)
		getScaleFactor    func(mon uintptr) int32
		x11WindowGetXID   func(gdkWin uintptr) uint64
	}

	gtk struct {
		ok              bool
		widgetGetWindow func(widget uintptr) uintptr
	}

	x11ErrorHandlerCB uintptr
)

func loadLinuxScreen() error {
	linuxScreenOnce.Do(func() {
		// Load GDK/GTK helpers (optional: used for scale factor matching mygo & WindowID).
		if libGDK, err := purego.Dlopen("libgdk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
			if bindOpt(libGDK, &gdk.displayGetDefault, "gdk_display_get_default") &&
				bindOpt(libGDK, &gdk.getNMonitors, "gdk_display_get_n_monitors") &&
				bindOpt(libGDK, &gdk.getMonitor, "gdk_display_get_monitor") &&
				bindOpt(libGDK, &gdk.getPrimaryMonitor, "gdk_display_get_primary_monitor") &&
				bindOpt(libGDK, &gdk.getGeometry, "gdk_monitor_get_geometry") &&
				bindOpt(libGDK, &gdk.getScaleFactor, "gdk_monitor_get_scale_factor") {
				gdk.ok = true
			}
			_ = bindOpt(libGDK, &gdk.x11WindowGetXID, "gdk_x11_window_get_xid")
		}
		if libGTK, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
			if bindOpt(libGTK, &gtk.widgetGetWindow, "gtk_widget_get_window") {
				gtk.ok = true
			}
		}

		// Load X11 for X11/XWayland screen capture and window listing.
		libX11, err := purego.Dlopen("libX11.so.6", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			linuxScreenErr = fmt.Errorf("screen: load libX11.so.6: %w", err)
			return
		}
		ok := bindOpt(libX11, &xlib.openDisplay, "XOpenDisplay") &&
			bindOpt(libX11, &xlib.closeDisplay, "XCloseDisplay") &&
			bindOpt(libX11, &xlib.defaultScreen, "XDefaultScreen") &&
			bindOpt(libX11, &xlib.defaultRootWindow, "XDefaultRootWindow") &&
			bindOpt(libX11, &xlib.displayWidth, "XDisplayWidth") &&
			bindOpt(libX11, &xlib.displayHeight, "XDisplayHeight") &&
			bindOpt(libX11, &xlib.getImage, "XGetImage") &&
			bindOpt(libX11, &xlib.destroyImage, "XDestroyImage") &&
			bindOpt(libX11, &xlib.internAtom, "XInternAtom") &&
			bindOpt(libX11, &xlib.getWindowProperty, "XGetWindowProperty") &&
			bindOpt(libX11, &xlib.free, "XFree") &&
			bindOpt(libX11, &xlib.getWindowAttributes, "XGetWindowAttributes") &&
			bindOpt(libX11, &xlib.translateCoords, "XTranslateCoordinates") &&
			bindOpt(libX11, &xlib.warpPointer, "XWarpPointer") &&
			bindOpt(libX11, &xlib.flush, "XFlush") &&
			bindOpt(libX11, &xlib.setErrorHandler, "XSetErrorHandler")
		if !ok {
			linuxScreenErr = errors.New("screen: required X11 symbols missing")
			return
		}
		x11ErrorHandlerCB = purego.NewCallback(func(dpy, errEvent uintptr) int32 { return 0 })

		if libRR, err := purego.Dlopen("libXrandr.so.2", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
			if bindOpt(libRR, &xrandr.getMonitors, "XRRGetMonitors") &&
				bindOpt(libRR, &xrandr.freeMonitors, "XRRFreeMonitors") {
				xrandr.ok = true
			}
		}
	})
	return linuxScreenErr
}

func bindOpt(lib uintptr, dst any, name string) bool {
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		return false
	}
	purego.RegisterFunc(dst, sym)
	return true
}

func cstr(s string) *byte {
	b := make([]byte, len(s)+1)
	copy(b, s)
	return &b[0]
}

func isWaylandSession() bool {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		return true
	}
	return strings.EqualFold(os.Getenv("XDG_SESSION_TYPE"), "wayland")
}

type linuxMonitor struct {
	id      uint32
	bounds  image.Rectangle // logical GDK/DIP coordinates
	pixels  image.Rectangle // physical pixel coordinates
	scale   float64
	primary bool
}

func openX11Display() (uintptr, error) {
	if err := loadLinuxScreen(); err != nil {
		return 0, err
	}
	dpy := xlib.openDisplay(nil)
	if dpy == 0 {
		return 0, errors.New("screen: unable to open X11 display")
	}
	return dpy, nil
}

func queryLinuxMonitors(dpy uintptr) []linuxMonitor {
	// Prefer GDK monitor geometry so coordinates match mygo's Screen.Displays()
	// and Window.SetBounds() exactly (including GTK integer scale factors).
	if gdk.ok {
		if gd := gdk.displayGetDefault(); gd != 0 {
			n := int(gdk.getNMonitors(gd))
			if n > 0 {
				primary := gdk.getPrimaryMonitor(gd)
				out := make([]linuxMonitor, 0, n)
				for i := range n {
					m := gdk.getMonitor(gd, int32(i))
					if m == 0 {
						continue
					}
					var geo gdkRect
					gdk.getGeometry(m, &geo)
					if geo.Width <= 0 || geo.Height <= 0 {
						continue
					}
					scale := int(gdk.getScaleFactor(m))
					if scale < 1 {
						scale = 1
					}
					bounds := image.Rect(int(geo.X), int(geo.Y), int(geo.X+geo.Width), int(geo.Y+geo.Height))
					pixels := image.Rect(bounds.Min.X*scale, bounds.Min.Y*scale, bounds.Max.X*scale, bounds.Max.Y*scale)
					out = append(out, linuxMonitor{
						id:      uint32(i + 1),
						bounds:  bounds,
						pixels:  pixels,
						scale:   float64(scale),
						primary: m == primary || (primary == 0 && i == 0),
					})
				}
				if len(out) > 0 {
					return sortPrimaryFirst(out)
				}
			}
		}
	}

	// Fallback to XRandR active monitors when GDK isn't initialized yet.
	if dpy != 0 && xrandr.ok {
		root := xlib.defaultRootWindow(dpy)
		var count int32
		ptr := xrandr.getMonitors(dpy, root, 1, &count)
		if ptr != nil && count > 0 {
			defer xrandr.freeMonitors(ptr)
			infos := unsafe.Slice(ptr, int(count))
			out := make([]linuxMonitor, 0, len(infos))
			for i, info := range infos {
				if info.Width <= 0 || info.Height <= 0 {
					continue
				}
				r := image.Rect(int(info.X), int(info.Y), int(info.X+info.Width), int(info.Y+info.Height))
				out = append(out, linuxMonitor{
					id:      uint32(i + 1),
					bounds:  r,
					pixels:  r,
					scale:   1,
					primary: info.Primary != 0 || i == 0,
				})
			}
			if len(out) > 0 {
				return sortPrimaryFirst(out)
			}
		}
	}

	// Last-resort single root screen fallback.
	if dpy != 0 {
		scr := xlib.defaultScreen(dpy)
		w := int(xlib.displayWidth(dpy, scr))
		h := int(xlib.displayHeight(dpy, scr))
		if w > 0 && h > 0 {
			r := image.Rect(0, 0, w, h)
			return []linuxMonitor{{id: 1, bounds: r, pixels: r, scale: 1, primary: true}}
		}
	}
	return nil
}

func sortPrimaryFirst(in []linuxMonitor) []linuxMonitor {
	for i, m := range in {
		if m.primary && i != 0 {
			in[0], in[i] = in[i], in[0]
			break
		}
	}
	return in
}

func (m linuxMonitor) display() Display {
	return Display{
		ID:      m.id,
		Bounds:  m.bounds,
		Scale:   m.scale,
		Primary: m.primary,
	}
}

// Displays returns the active displays, with the primary display first.
func Displays() ([]Display, error) {
	x11Mu.Lock()
	defer x11Mu.Unlock()

	var dpy uintptr
	if err := loadLinuxScreen(); err == nil {
		dpy = xlib.openDisplay(nil)
		if dpy != 0 {
			defer xlib.closeDisplay(dpy)
		}
	}
	mons := queryLinuxMonitors(dpy)
	if len(mons) == 0 {
		return nil, errors.New("screen: no active display")
	}
	out := make([]Display, len(mons))
	for i, m := range mons {
		out[i] = m.display()
	}
	return out, nil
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
	if isWaylandSession() {
		if shots, err := captureAllWayland(); err == nil {
			return shots, nil
		}
	}

	x11Mu.Lock()
	defer x11Mu.Unlock()

	dpy, err := openX11Display()
	if err != nil {
		return nil, err
	}
	defer xlib.closeDisplay(dpy)

	mons := queryLinuxMonitors(dpy)
	if len(mons) == 0 {
		return nil, errors.New("screen: no active display")
	}
	root := xlib.defaultRootWindow(dpy)
	scr := xlib.defaultScreen(dpy)
	rootBounds := image.Rect(0, 0, int(xlib.displayWidth(dpy, scr)), int(xlib.displayHeight(dpy, scr)))

	shots := make([]Shot, 0, len(mons))
	for _, m := range mons {
		img, err := captureX11Drawable(dpy, root, m.pixels.Intersect(rootBounds))
		if err != nil {
			return nil, err
		}
		d := m.display()
		if d.Bounds.Dx() > 0 {
			d.Scale = float64(img.Bounds().Dx()) / float64(d.Bounds.Dx())
		}
		shots = append(shots, Shot{Display: d, Image: img})
	}
	return shots, nil
}

// CaptureDisplay captures the display identified by id.
func CaptureDisplay(id uint32, options Options) (Shot, error) {
	shots, err := CaptureAll(options)
	if err != nil {
		return Shot{}, err
	}
	for _, s := range shots {
		if s.Display.ID == id {
			return s, nil
		}
	}
	return Shot{}, fmt.Errorf("所选显示器已断开")
}

// CaptureDisplayRegion captures either the whole display or a cropped pixel region.
func CaptureDisplayRegion(id uint32, localPixels image.Rectangle, options Options) (Shot, error) {
	shot, err := CaptureDisplay(id, options)
	if err != nil || localPixels.Empty() {
		return shot, err
	}
	clamped := localPixels.Add(shot.Image.Rect.Min).Intersect(shot.Image.Rect)
	if clamped.Empty() {
		return Shot{}, fmt.Errorf("screen: invalid capture region %v", localPixels)
	}
	sub := image.NewRGBA(image.Rectangle{Max: clamped.Size()})
	for y := 0; y < clamped.Dy(); y++ {
		srcOff := (clamped.Min.Y+y-shot.Image.Rect.Min.Y)*shot.Image.Stride + (clamped.Min.X-shot.Image.Rect.Min.X)*4
		copy(sub.Pix[y*sub.Stride:y*sub.Stride+clamped.Dx()*4], shot.Image.Pix[srcOff:srcOff+clamped.Dx()*4])
	}
	shot.Image = sub
	return shot, nil
}

// captureAllWayland tries common Wayland screenshot helpers (grim,
// gnome-screenshot, spectacle) and slices the captured desktop across monitors.
func captureAllWayland() ([]Shot, error) {
	full, err := grabWaylandFullScreen()
	if err != nil {
		return nil, err
	}

	x11Mu.Lock()
	_ = loadLinuxScreen()
	mons := queryLinuxMonitors(0)
	x11Mu.Unlock()

	if len(mons) == 0 {
		b := full.Bounds()
		return []Shot{{
			Display: Display{ID: 1, Bounds: image.Rect(0, 0, b.Dx(), b.Dy()), Scale: 1, Primary: true},
			Image:   full,
		}}, nil
	}

	var minX, minY int
	for i, m := range mons {
		if i == 0 || m.pixels.Min.X < minX {
			minX = m.pixels.Min.X
		}
		if i == 0 || m.pixels.Min.Y < minY {
			minY = m.pixels.Min.Y
		}
	}
	shots := make([]Shot, 0, len(mons))
	for _, m := range mons {
		src := m.pixels.Sub(image.Pt(minX, minY)).Intersect(full.Bounds())
		if src.Empty() {
			continue
		}
		sub := image.NewRGBA(image.Rect(0, 0, src.Dx(), src.Dy()))
		draw.Draw(sub, sub.Bounds(), full, src.Min, draw.Src)
		d := m.display()
		if d.Bounds.Dx() > 0 {
			d.Scale = float64(sub.Bounds().Dx()) / float64(d.Bounds.Dx())
		}
		shots = append(shots, Shot{Display: d, Image: sub})
	}
	if len(shots) == 0 {
		return nil, errors.New("screen: wayland screenshot did not match any display")
	}
	return shots, nil
}

func grabWaylandFullScreen() (*image.RGBA, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// grim outputs PNG to stdout directly on wlroots compositors (Sway/Hyprland/etc).
	if path, err := exec.LookPath("grim"); err == nil {
		out, err := exec.CommandContext(ctx, path, "-t", "png", "-").Output()
		if err == nil {
			if img, decErr := decodePNGToRGBA(out); decErr == nil {
				return img, nil
			}
		}
	}

	tmp, err := os.CreateTemp("", "pinweld-wayland-*.png")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	for _, tool := range []struct {
		bin  string
		args []string
	}{
		{"gnome-screenshot", []string{"-f", tmpPath}},
		{"spectacle", []string{"-b", "-n", "-f", "-o", tmpPath}},
	} {
		path, err := exec.LookPath(tool.bin)
		if err != nil {
			continue
		}
		if err := exec.CommandContext(ctx, path, tool.args...).Run(); err == nil {
			if raw, readErr := os.ReadFile(tmpPath); readErr == nil && len(raw) > 0 {
				if img, decErr := decodePNGToRGBA(raw); decErr == nil {
					return img, nil
				}
			}
		}
	}
	return nil, errors.New("screen: Wayland screenshot requires grim, gnome-screenshot, or spectacle")
}

func decodePNGToRGBA(raw []byte) (*image.RGBA, error) {
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if rgba, ok := decoded.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba, nil
	}
	b := decoded.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), decoded, b.Min, draw.Src)
	return out, nil
}

func captureX11Drawable(dpy uintptr, drawable uint64, rect image.Rectangle) (*image.RGBA, error) {
	w, h := rect.Dx(), rect.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("screen: invalid capture size %dx%d", w, h)
	}
	prev := xlib.setErrorHandler(x11ErrorHandlerCB)
	defer xlib.setErrorHandler(prev)

	ximg := xlib.getImage(dpy, drawable, int32(rect.Min.X), int32(rect.Min.Y), uint32(w), uint32(h), x11AllPlanes, x11ZPixmap)
	if ximg == nil {
		return nil, errors.New("screen: XGetImage failed")
	}
	defer xlib.destroyImage(ximg)

	if ximg.Data == nil || ximg.Width <= 0 || ximg.Height <= 0 || ximg.BytesPerLine <= 0 {
		return nil, errors.New("screen: empty XImage")
	}
	return xImageToRGBA(ximg), nil
}

func xImageToRGBA(ximg *x11Image) *image.RGBA {
	w, h := int(ximg.Width), int(ximg.Height)
	bpp := int(ximg.BitsPerPixel) / 8
	stride := int(ximg.BytesPerLine)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if bpp < 3 || stride < w*bpp {
		return out
	}
	data := unsafe.Slice((*byte)(ximg.Data), stride*h)

	rShift := trailingZeros64(ximg.RedMask)
	gShift := trailingZeros64(ximg.GreenMask)
	bShift := trailingZeros64(ximg.BlueMask)
	fastBGRA := bpp == 4 && ximg.ByteOrder == 0 &&
		ximg.RedMask == 0x00ff0000 && ximg.GreenMask == 0x0000ff00 && ximg.BlueMask == 0x000000ff

	for y := range h {
		srcRow := data[y*stride : y*stride+w*bpp]
		dstRow := out.Pix[y*out.Stride : y*out.Stride+w*4]
		if fastBGRA {
			for x := 0; x < w*4; x += 4 {
				dstRow[x] = srcRow[x+2]
				dstRow[x+1] = srcRow[x+1]
				dstRow[x+2] = srcRow[x]
				dstRow[x+3] = 0xFF
			}
			continue
		}
		for x := range w {
			off := x * bpp
			var px uint64
			if ximg.ByteOrder == 1 { // MSBFirst
				for k := range bpp {
					px = (px << 8) | uint64(srcRow[off+k])
				}
			} else { // LSBFirst
				for k := range bpp {
					px |= uint64(srcRow[off+k]) << (8 * k)
				}
			}
			dstOff := x * 4
			dstRow[dstOff] = byte((px & ximg.RedMask) >> rShift)
			dstRow[dstOff+1] = byte((px & ximg.GreenMask) >> gShift)
			dstRow[dstOff+2] = byte((px & ximg.BlueMask) >> bShift)
			dstRow[dstOff+3] = 0xFF
		}
	}
	return out
}

func trailingZeros64(v uint64) uint {
	if v == 0 {
		return 0
	}
	var n uint
	for v&1 == 0 {
		v >>= 1
		n++
	}
	return n
}

// CaptureWindow captures a single window's image and returns its RGBA pixels
// along with the display scale factor.
func CaptureWindow(window Window, cursor bool) (*image.RGBA, float64, error) {
	if window.ID == 0 {
		return nil, 0, errors.New("screen: invalid window ID")
	}
	x11Mu.Lock()
	defer x11Mu.Unlock()

	dpy, err := openX11Display()
	if err != nil {
		return nil, 0, err
	}
	defer xlib.closeDisplay(dpy)

	var attrs x11WindowAttributes
	prev := xlib.setErrorHandler(x11ErrorHandlerCB)
	ok := xlib.getWindowAttributes(dpy, uint64(window.ID), &attrs)
	xlib.setErrorHandler(prev)
	if ok == 0 || attrs.MapState != x11IsViewable || attrs.Width <= 0 || attrs.Height <= 0 {
		return nil, 0, errors.New("所选窗口已关闭或不可见")
	}

	scale := monitorScaleForPoint(queryLinuxMonitors(dpy), window.Bounds.Min)
	if img, err := captureX11Drawable(dpy, uint64(window.ID), image.Rect(0, 0, int(attrs.Width), int(attrs.Height))); err == nil {
		return img, scale, nil
	}

	// Fallback to cropping the root window at the window's translated coordinates.
	root := xlib.defaultRootWindow(dpy)
	var rx, ry int32
	var child uint64
	if xlib.translateCoords(dpy, uint64(window.ID), root, 0, 0, &rx, &ry, &child) == 0 {
		return nil, 0, errors.New("无法获取窗口坐标")
	}
	scr := xlib.defaultScreen(dpy)
	rootRect := image.Rect(0, 0, int(xlib.displayWidth(dpy, scr)), int(xlib.displayHeight(dpy, scr)))
	crop := image.Rect(int(rx), int(ry), int(rx+attrs.Width), int(ry+attrs.Height)).Intersect(rootRect)
	img, err := captureX11Drawable(dpy, root, crop)
	if err != nil {
		return nil, 0, err
	}
	return img, scale, nil
}

func monitorScaleForPoint(mons []linuxMonitor, pt image.Point) float64 {
	for _, m := range mons {
		if pt.In(m.bounds) && m.scale > 0 {
			return m.scale
		}
	}
	if len(mons) > 0 && mons[0].scale > 0 {
		return mons[0].scale
	}
	return 1
}

// WindowID maps a mygo GtkWindow* native handle to its X11 Window ID on X11.
func WindowID(nativeWindow uintptr) uint32 {
	if nativeWindow == 0 {
		return 0
	}
	_ = loadLinuxScreen()
	if !gtk.ok || gdk.x11WindowGetXID == nil {
		return 0
	}
	gdkWin := gtk.widgetGetWindow(nativeWindow)
	if gdkWin == 0 {
		return 0
	}
	return uint32(gdk.x11WindowGetXID(gdkWin))
}

func WarpCursor(x, y float64) bool {
	x11Mu.Lock()
	defer x11Mu.Unlock()

	dpy, err := openX11Display()
	if err != nil {
		return false
	}
	defer xlib.closeDisplay(dpy)

	mons := queryLinuxMonitors(dpy)
	px, py := int32(math.Round(x)), int32(math.Round(y))
	for _, m := range mons {
		pt := image.Pt(int(px), int(py))
		if pt.In(m.bounds) {
			px = int32(math.Round(x * m.scale))
			py = int32(math.Round(y * m.scale))
			break
		}
	}
	root := xlib.defaultRootWindow(dpy)
	xlib.warpPointer(dpy, x11WindowNone, root, 0, 0, 0, 0, px, py)
	xlib.flush(dpy)
	return true
}

// windows lists visible top-level windows on screen in Z-order (topmost first)
// using the EWMH _NET_CLIENT_LIST_STACKING property.
func windows() ([]Window, error) {
	x11Mu.Lock()
	defer x11Mu.Unlock()

	dpy, err := openX11Display()
	if err != nil {
		return nil, err
	}
	defer xlib.closeDisplay(dpy)

	prev := xlib.setErrorHandler(x11ErrorHandlerCB)
	defer xlib.setErrorHandler(prev)

	root := xlib.defaultRootWindow(dpy)
	atomStacking := xlib.internAtom(dpy, cstr("_NET_CLIENT_LIST_STACKING"), 1)
	if atomStacking == 0 {
		atomStacking = xlib.internAtom(dpy, cstr("_NET_CLIENT_LIST"), 1)
	}
	if atomStacking == 0 {
		return nil, nil
	}

	raw, fmtBits, count := getX11Property(dpy, root, atomStacking)
	if len(raw) == 0 || count == 0 || fmtBits != 32 {
		return nil, nil
	}

	atomPID := xlib.internAtom(dpy, cstr("_NET_WM_PID"), 1)
	atomName := xlib.internAtom(dpy, cstr("_NET_WM_NAME"), 1)
	atomWMName := xlib.internAtom(dpy, cstr("WM_NAME"), 1)
	atomDesktop := xlib.internAtom(dpy, cstr("_NET_WM_DESKTOP"), 1)
	atomCurrentDesktop := xlib.internAtom(dpy, cstr("_NET_CURRENT_DESKTOP"), 1)
	currentDesktop, hasCurrentDesktop := getX11Cardinal(dpy, root, atomCurrentDesktop)

	mons := queryLinuxMonitors(dpy)
	// EWMH _NET_CLIENT_LIST_STACKING is bottom-to-top; iterate in reverse for topmost first.
	// On 64-bit Xlib, format 32 properties are stored as arrays of C `unsigned long` (8 bytes each).
	elemSize := int(unsafe.Sizeof(uintptr(0)))
	if len(raw) < count*elemSize {
		count = len(raw) / elemSize
	}

	out := make([]Window, 0, count)
	for i := count - 1; i >= 0; i-- {
		winID := readUintptrLE(raw[i*elemSize : (i+1)*elemSize])
		if winID == 0 {
			continue
		}
		if hasCurrentDesktop && atomDesktop != 0 {
			if desk, ok := getX11Cardinal(dpy, uint64(winID), atomDesktop); ok && desk != 0xFFFFFFFF && desk != currentDesktop {
				continue
			}
		}
		var attrs x11WindowAttributes
		if xlib.getWindowAttributes(dpy, uint64(winID), &attrs) == 0 || attrs.MapState != x11IsViewable {
			continue
		}
		if attrs.Width <= 1 || attrs.Height <= 1 {
			continue
		}
		var rx, ry int32
		var child uint64
		if xlib.translateCoords(dpy, uint64(winID), root, 0, 0, &rx, &ry, &child) == 0 {
			continue
		}
		pxRect := image.Rect(int(rx), int(ry), int(rx+attrs.Width), int(ry+attrs.Height))
		dipRect := x11PixelsToLogical(mons, pxRect)
		if dipRect.Dx() <= 1 || dipRect.Dy() <= 1 {
			continue
		}
		var pid int
		if atomPID != 0 {
			if v, ok := getX11Cardinal(dpy, uint64(winID), atomPID); ok {
				pid = int(v)
			}
		}
		title := getX11StringProp(dpy, uint64(winID), atomName)
		if title == "" {
			title = getX11StringProp(dpy, uint64(winID), atomWMName)
		}
		out = append(out, Window{
			ID:     uint32(winID),
			PID:    pid,
			Owner:  linuxProcessName(pid),
			Title:  title,
			Bounds: dipRect,
			Layer:  0,
			Alpha:  1,
		})
	}
	return out, nil
}

func x11PixelsToLogical(mons []linuxMonitor, px image.Rectangle) image.Rectangle {
	scale := 1.0
	for _, m := range mons {
		if !px.Intersect(m.pixels).Empty() && m.scale > 0 {
			scale = m.scale
			break
		}
	}
	if scale == 1 {
		return px
	}
	return image.Rect(
		int(math.Round(float64(px.Min.X)/scale)),
		int(math.Round(float64(px.Min.Y)/scale)),
		int(math.Round(float64(px.Max.X)/scale)),
		int(math.Round(float64(px.Max.Y)/scale)),
	)
}

func frontmostPID() int {
	x11Mu.Lock()
	defer x11Mu.Unlock()

	dpy, err := openX11Display()
	if err != nil {
		return 0
	}
	defer xlib.closeDisplay(dpy)

	prev := xlib.setErrorHandler(x11ErrorHandlerCB)
	defer xlib.setErrorHandler(prev)

	root := xlib.defaultRootWindow(dpy)
	atomActive := xlib.internAtom(dpy, cstr("_NET_ACTIVE_WINDOW"), 1)
	atomPID := xlib.internAtom(dpy, cstr("_NET_WM_PID"), 1)
	if atomActive == 0 || atomPID == 0 {
		return 0
	}
	activeWin, ok := getX11Cardinal(dpy, root, atomActive)
	if !ok || activeWin == 0 {
		return 0
	}
	pid, ok := getX11Cardinal(dpy, uint64(activeWin), atomPID)
	if !ok {
		return 0
	}
	return int(pid)
}

func getX11Property(dpy uintptr, win, prop uint64) ([]byte, int, int) {
	if prop == 0 {
		return nil, 0, 0
	}
	var actualType uint64
	var actualFormat int32
	var nitems, bytesAfter uint64
	var dataPtr unsafe.Pointer
	res := xlib.getWindowProperty(dpy, win, prop, 0, 65536, 0, x11AnyProperty,
		&actualType, &actualFormat, &nitems, &bytesAfter, &dataPtr)
	if res != x11Success || dataPtr == nil {
		return nil, 0, 0
	}
	defer xlib.free(dataPtr)

	if nitems == 0 || actualFormat == 0 {
		return nil, int(actualFormat), 0
	}
	var unit int
	switch actualFormat {
	case 8:
		unit = 1
	case 16:
		unit = 2
	case 32:
		unit = int(unsafe.Sizeof(uintptr(0)))
	default:
		return nil, 0, 0
	}
	total := int(nitems) * unit
	buf := make([]byte, total)
	copy(buf, unsafe.Slice((*byte)(dataPtr), total))
	return buf, int(actualFormat), int(nitems)
}

func getX11Cardinal(dpy uintptr, win, prop uint64) (uint32, bool) {
	raw, fmtBits, count := getX11Property(dpy, win, prop)
	if fmtBits != 32 || count < 1 {
		return 0, false
	}
	elemSize := int(unsafe.Sizeof(uintptr(0)))
	if len(raw) < elemSize {
		return 0, false
	}
	return uint32(readUintptrLE(raw[:elemSize])), true
}

func getX11StringProp(dpy uintptr, win, prop uint64) string {
	raw, fmtBits, _ := getX11Property(dpy, win, prop)
	if fmtBits != 8 || len(raw) == 0 {
		return ""
	}
	if i := bytes.IndexByte(raw, 0); i >= 0 {
		raw = raw[:i]
	}
	return strings.TrimSpace(string(raw))
}

func readUintptrLE(b []byte) uintptr {
	if len(b) >= 8 {
		return uintptr(binary.LittleEndian.Uint64(b[:8]))
	}
	return uintptr(binary.LittleEndian.Uint32(b[:4]))
}

func linuxProcessName(pid int) string {
	if pid <= 0 {
		return ""
	}
	if data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm"); err == nil {
		if name := strings.TrimSpace(string(data)); name != "" {
			return name
		}
	}
	if target, err := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe"); err == nil {
		return filepath.Base(target)
	}
	return ""
}
