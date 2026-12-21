//go:build darwin

package screen

import (
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"pinweld/internal/bridge"
)

// cgRect is CGRect: a rectangle of the display's points.
type cgRect struct {
	X, Y, Width, Height float64
}

var (
	cgOnce sync.Once
	cgErr  error
)

// cg holds the CoreGraphics functions the package calls, bound once.
var cg struct {
	activeDisplays func(max uint32, ids *uint32, count *uint32) int32
	mainDisplay    func() uint32
	bounds         func(id uint32) cgRect
	pixelsWide     func(id uint32) uint
	createImage    func(id uint32) uintptr
	imageWidth     func(img uintptr) uint
	imageHeight    func(img uintptr) uint
	imageRetain    func(img uintptr) uintptr
	imageRelease   func(img uintptr)
	ctxCreate      func(data unsafe.Pointer, w, h, bitsPerComponent, bytesPerRow uint, space uintptr, info uint32) uintptr
	ctxDraw        func(ctx uintptr, img uintptr, r cgRect)
	ctxRelease     func(ctx uintptr)
	space          uintptr // sRGB
	preflight      func() bool
	windowLevel    func(key int32) int32
}

func load() error {
	cgOnce.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cgErr = fmt.Errorf("screen: load CoreGraphics: %w", err)
			return
		}
		for _, bind := range []struct {
			dst  any
			name string
			opt  bool
		}{
			{&cg.activeDisplays, "CGGetActiveDisplayList", false},
			{&cg.mainDisplay, "CGMainDisplayID", false},
			{&cg.bounds, "CGDisplayBounds", false},
			{&cg.pixelsWide, "CGDisplayPixelsWide", false},
			{&cg.createImage, "CGDisplayCreateImage", true},
			{&cg.imageWidth, "CGImageGetWidth", false},
			{&cg.imageHeight, "CGImageGetHeight", false},
			{&cg.imageRetain, "CGImageRetain", false},
			{&cg.imageRelease, "CGImageRelease", false},
			{&cg.ctxCreate, "CGBitmapContextCreate", false},
			{&cg.ctxDraw, "CGContextDrawImage", false},
			{&cg.ctxRelease, "CGContextRelease", false},
			{&cg.preflight, "CGPreflightScreenCaptureAccess", true},
			{&cg.windowLevel, "CGWindowLevelForKey", false},
		} {
			sym, err := purego.Dlsym(lib, bind.name)
			if err != nil {
				if bind.opt {
					continue
				}
				cgErr = fmt.Errorf("screen: %s: %w", bind.name, err)
				return
			}
			purego.RegisterFunc(bind.dst, sym)
		}
		// The sRGB color space, so that the pixels come as the screen
		// draws them, not in the display's own gamut.
		if name := bridge.Key("CoreGraphics", "kCGColorSpaceSRGB"); name != 0 {
			create, err := purego.Dlsym(lib, "CGColorSpaceCreateWithName")
			if err == nil {
				cg.space, _, _ = purego.SyscallN(create, name)
			}
		}
		if cg.space == 0 {
			// Device RGB does: colors are off only on wide gamut displays.
			var create func() uintptr
			if sym, err := purego.Dlsym(lib, "CGColorSpaceCreateDeviceRGB"); err == nil {
				purego.RegisterFunc(&create, sym)
				cg.space = create()
			}
		}
	})
	return cgErr
}

// HideDesktopIconsSupported reports whether hiding desktop icons during capture
// is supported on this platform.
func HideDesktopIconsSupported() bool { return true }

// Authorized reports whether the app may record the screen, without asking.
func Authorized() bool {
	if err := load(); err != nil {
		return false
	}
	if cg.preflight == nil {
		return true // the system keeps no such permission
	}
	return cg.preflight()
}

// Displays returns the active displays, the primary one first.
func Displays() ([]Display, error) {
	if err := load(); err != nil {
		return nil, err
	}
	var ids [16]uint32
	var n uint32
	if st := cg.activeDisplays(uint32(len(ids)), &ids[0], &n); st != 0 {
		return nil, fmt.Errorf("screen: list displays: CGError %d", st)
	}
	main := cg.mainDisplay()
	out := make([]Display, 0, n)
	for i := 0; i < int(n); i++ {
		id := ids[i]
		b := cg.bounds(id)
		w, h := int(math.Round(b.Width)), int(math.Round(b.Height))
		if w <= 0 || h <= 0 {
			continue
		}
		d := Display{
			ID:      id,
			Bounds:  image.Rect(int(math.Round(b.X)), int(math.Round(b.Y)), int(math.Round(b.X))+w, int(math.Round(b.Y))+h),
			Scale:   1,
			Primary: id == main,
		}
		if pw := int(cg.pixelsWide(id)); pw > 0 {
			d.Scale = float64(pw) / float64(w)
		}
		out = append(out, d)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("screen: no active display")
	}
	// Primary first, as mygo.Screen.Displays and the menu bar expect.
	for i, d := range out {
		if d.Primary && i != 0 {
			out[0], out[i] = out[i], out[0]
			break
		}
	}
	return out, nil
}

// Capture returns the pixels of d, the whole display.
func Capture(d Display) (*image.RGBA, error) {
	if err := load(); err != nil {
		return nil, err
	}
	shots, err := captureDisplays([]Display{d}, Options{})
	if err != nil {
		return nil, err
	}
	return shots[0].Image, nil
}

func captureCG(d Display) (*image.RGBA, error) {
	if cg.createImage == nil {
		return nil, ErrUnsupported
	}
	img := cg.createImage(d.ID)
	if img == 0 {
		if !Authorized() {
			return nil, fmt.Errorf("screen: CoreGraphics display %d: %w", d.ID, ErrDenied)
		}
		return nil, fmt.Errorf("screen: display %d gave no image", d.ID)
	}
	defer cg.imageRelease(img)
	return rgba(d.ID, img)
}

func rgba(displayID uint32, img uintptr) (*image.RGBA, error) {
	w, h := int(cg.imageWidth(img)), int(cg.imageHeight(img))
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("screen: display %d image is %dx%d", displayID, w, h)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	const premultipliedLast, byteOrder32Big = 1, 4 << 12
	ctx := cg.ctxCreate(unsafe.Pointer(&out.Pix[0]), uint(w), uint(h), 8, uint(out.Stride), cg.space, premultipliedLast|byteOrder32Big)
	if ctx == 0 {
		return nil, fmt.Errorf("screen: no bitmap context for %dx%d", w, h)
	}
	cg.ctxDraw(ctx, img, cgRect{Width: float64(w), Height: float64(h)})
	cg.ctxRelease(ctx)
	return out, nil
}

// CaptureAll captures every display, in parallel, and returns the shots in
// the order of Displays.
func CaptureAll(options Options) ([]Shot, error) {
	ds, err := Displays()
	if err != nil {
		return nil, err
	}
	return captureDisplays(ds, options)
}

func CaptureDisplay(id uint32, options Options) (Shot, error) {
	return CaptureDisplayRegion(id, image.Rectangle{}, options)
}

// CaptureDisplayRegion captures either the whole display (when localPixels is
// empty) or only the display-local physical pixel rectangle localPixels.
func CaptureDisplayRegion(id uint32, localPixels image.Rectangle, options Options) (Shot, error) {
	displays, err := Displays()
	if err != nil {
		return Shot{}, err
	}
	for _, display := range displays {
		if display.ID == id {
			if !Authorized() {
				return Shot{}, ErrDenied
			}
			if localPixels.Empty() {
				shots, err := captureSCK([]Display{display}, options)
				if err != nil {
					return Shot{}, err
				}
				return shots[0], nil
			}
			img, err := captureSCKDisplayOnlyRegion(display, localPixels, options)
			if err != nil {
				return Shot{}, err
			}
			return Shot{Display: display, Image: img}, nil
		}
	}
	return Shot{}, fmt.Errorf("所选显示器已断开")
}

func captureDisplays(ds []Display, options Options) ([]Shot, error) {
	if !Authorized() {
		return nil, ErrDenied
	}
	shots, err := captureSCK(ds, options)
	if err == nil || errors.Is(err, ErrDenied) || options.HideDesktopIcons {
		return shots, err
	}
	if cg.createImage == nil {
		return nil, err
	}
	if !Authorized() {
		return nil, fmt.Errorf("%w: %w", ErrDenied, err)
	}
	if !errors.Is(err, ErrUnsupported) {
		log.Printf("ScreenCaptureKit: %v; retrying the capture with CoreGraphics", err)
	}
	cursor := pointerImage{}
	if options.IncludeCursor {
		cursor = capturePointer()
	}
	shots, cgErr := captureBatch(ds, captureCG)
	if cgErr == nil && cursor.image != nil {
		for _, shot := range shots {
			cursor.draw(shot)
		}
	}
	if cgErr == nil || errors.Is(err, ErrUnsupported) {
		return shots, cgErr
	}
	if errors.Is(cgErr, ErrDenied) {
		return nil, err
	}
	return nil, errors.Join(err, cgErr)
}

func WindowID(nativeWindow uintptr) uint32 {
	if nativeWindow != 0 {
		if number := bridge.SendInt(nativeWindow, bridge.Sel("windowNumber")); number > 0 {
			return uint32(number)
		}
	}
	return 0
}

func captureBatch(ds []Display, capture func(Display) (*image.RGBA, error)) ([]Shot, error) {
	shots := make([]Shot, len(ds))
	errs := make([]error, len(ds))
	var wg sync.WaitGroup
	for i, d := range ds {
		wg.Add(1)
		go func(i int, d Display) {
			defer wg.Done()
			img, err := capture(d)
			if err != nil {
				errs[i] = err
				return
			}
			// Trust the pixels, not the geometry: a display whose
			// scale the system reports oddly still maps right.
			if d.Bounds.Dx() > 0 {
				d.Scale = float64(img.Bounds().Dx()) / float64(d.Bounds.Dx())
			}
			shots[i] = Shot{Display: d, Image: img}
		}(i, d)
	}
	wg.Wait()
	for _, err := range errs {
		if errors.Is(err, ErrDenied) {
			return nil, err
		}
	}
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return shots, nil
}
