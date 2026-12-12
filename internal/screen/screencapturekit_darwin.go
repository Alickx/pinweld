package screen

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"
	"pinweld/internal/bridge"
)

var sckErrorDomain uintptr

const sckUserDeclined = -3801

var loadSCK = sync.OnceValue(func() error {
	if err := bridge.Load("ScreenCaptureKit"); err != nil {
		return fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	manager := objc.ID(objc.GetClass("SCScreenshotManager"))
	if manager == 0 || !objc.Send[bool](manager, objc.RegisterName("respondsToSelector:"), objc.RegisterName("captureImageWithFilter:configuration:completionHandler:")) {
		return ErrUnsupported
	}
	sckErrorDomain = bridge.Key("ScreenCaptureKit", "SCStreamErrorDomain")
	return nil
})

func captureSCK(displays []Display, options Options) ([]Shot, error) {
	if err := loadSCK(); err != nil {
		return nil, err
	}
	defer sckPool()()
	content, err := awaitSCK("list displays", retainObject, releaseObject, func(block objc.Block) {
		objc.ID(objc.GetClass("SCShareableContent")).Send(objc.RegisterName("getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:"), false, false, block)
	})
	if err != nil {
		return nil, err
	}
	defer releaseObject(content)
	byID := make(map[uint32]objc.ID, len(displays))
	for _, display := range bridge.Items(uintptr(content.Send(objc.RegisterName("displays")))) {
		id := objc.ID(display)
		byID[objc.Send[uint32](id, objc.RegisterName("displayID"))] = id
	}
	var omitted []uintptr
	if len(options.ExcludeWindows) != 0 || options.HideDesktopIcons {
		const desktopIconWindowLevelKey = 18
		iconLevel := int(cg.windowLevel(desktopIconWindowLevelKey))
		for _, window := range bridge.Items(uintptr(content.Send(objc.RegisterName("windows")))) {
			native := objc.ID(window)
			id := objc.Send[uint32](native, objc.RegisterName("windowID"))
			if slices.Contains(options.ExcludeWindows, id) || options.HideDesktopIcons && isDesktopIcons(native, iconLevel) {
				omitted = append(omitted, window)
			}
		}
	}
	excluded := bridge.NewArray(omitted...)
	defer bridge.Release(excluded)
	return captureBatch(displays, func(display Display) (*image.RGBA, error) {
		scDisplay := byID[display.ID]
		if scDisplay == 0 {
			return nil, fmt.Errorf("screen: display %d missing from ScreenCaptureKit", display.ID)
		}
		return captureSCKDisplay(display.ID, scDisplay, objc.ID(excluded), image.Rectangle{}, options.IncludeCursor)
	})
}

func captureSCKDisplayOnlyRegion(display Display, region image.Rectangle, options Options) (*image.RGBA, error) {
	if err := loadSCK(); err != nil {
		return nil, err
	}
	defer sckPool()()
	content, err := awaitSCK("list displays", retainObject, releaseObject, func(block objc.Block) {
		objc.ID(objc.GetClass("SCShareableContent")).Send(objc.RegisterName("getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:"), false, false, block)
	})
	if err != nil {
		return nil, err
	}
	defer releaseObject(content)
	var scDisplay objc.ID
	for _, item := range bridge.Items(uintptr(content.Send(objc.RegisterName("displays")))) {
		id := objc.ID(item)
		if objc.Send[uint32](id, objc.RegisterName("displayID")) == display.ID {
			scDisplay = id
			break
		}
	}
	if scDisplay == 0 {
		return nil, fmt.Errorf("screen: display %d missing from ScreenCaptureKit", display.ID)
	}
	var omitted []uintptr
	if len(options.ExcludeWindows) != 0 || options.HideDesktopIcons {
		const desktopIconWindowLevelKey = 18
		iconLevel := int(cg.windowLevel(desktopIconWindowLevelKey))
		for _, window := range bridge.Items(uintptr(content.Send(objc.RegisterName("windows")))) {
			native := objc.ID(window)
			id := objc.Send[uint32](native, objc.RegisterName("windowID"))
			if slices.Contains(options.ExcludeWindows, id) || options.HideDesktopIcons && isDesktopIcons(native, iconLevel) {
				omitted = append(omitted, window)
			}
		}
	}
	excluded := bridge.NewArray(omitted...)
	defer bridge.Release(excluded)
	return captureSCKDisplay(display.ID, scDisplay, objc.ID(excluded), region, options.IncludeCursor)
}

func isDesktopIcons(window objc.ID, level int) bool {
	if objc.Send[int](window, objc.RegisterName("windowLayer")) != level {
		return false
	}
	owner := window.Send(objc.RegisterName("owningApplication"))
	return bridge.String(uintptr(owner.Send(objc.RegisterName("bundleIdentifier")))) == "com.apple.finder"
}

func CaptureWindow(window Window, cursor bool) (*image.RGBA, float64, error) {
	if !Authorized() {
		return nil, 0, ErrDenied
	}
	if err := loadSCK(); err != nil {
		return nil, 0, err
	}
	defer sckPool()()
	content, err := awaitSCK("list windows", retainObject, releaseObject, func(block objc.Block) {
		objc.ID(objc.GetClass("SCShareableContent")).Send(objc.RegisterName("getShareableContentExcludingDesktopWindows:onScreenWindowsOnly:completionHandler:"), true, false, block)
	})
	if err != nil {
		return nil, 0, err
	}
	defer releaseObject(content)
	var target objc.ID
	for _, item := range bridge.Items(uintptr(content.Send(objc.RegisterName("windows")))) {
		candidate := objc.ID(item)
		if objc.Send[uint32](candidate, objc.RegisterName("windowID")) == window.ID {
			owner := candidate.Send(objc.RegisterName("owningApplication"))
			if objc.Send[int32](owner, objc.RegisterName("processID")) == int32(window.PID) {
				target = candidate
				break
			}
		}
	}
	if target == 0 {
		return nil, 0, fmt.Errorf("所选窗口已关闭或不能被捕获")
	}
	filter := objc.ID(objc.GetClass("SCContentFilter")).Send(objc.RegisterName("alloc")).Send(objc.RegisterName("initWithDesktopIndependentWindow:"), target)
	if filter == 0 {
		return nil, 0, ErrUnsupported
	}
	defer releaseObject(filter)
	config := objc.ID(objc.GetClass("SCStreamConfiguration")).Send(objc.RegisterName("new"))
	defer releaseObject(config)
	frame := bridge.SendRect(uintptr(filter), bridge.Sel("contentRect"))
	scale := float64(objc.Send[float32](filter, objc.RegisterName("pointPixelScale")))
	width, height := int(math.Round(frame.Width*scale)), int(math.Round(frame.Height*scale))
	if width < 1 || height < 1 || int64(width)*int64(height) > 60_000_000 {
		return nil, 0, fmt.Errorf("所选窗口的像素尺寸不受支持")
	}
	config.Send(objc.RegisterName("setWidth:"), width)
	config.Send(objc.RegisterName("setHeight:"), height)
	config.Send(objc.RegisterName("setIgnoreShadowsSingleWindow:"), true)
	config.Send(objc.RegisterName("setIgnoreGlobalClipSingleWindow:"), true)
	config.Send(objc.RegisterName("setShouldBeOpaque:"), false)
	config.Send(objc.RegisterName("setShowsCursor:"), cursor)
	result, err := awaitSCK("capture window", retainImage, releaseImage, func(block objc.Block) {
		objc.ID(objc.GetClass("SCScreenshotManager")).Send(objc.RegisterName("captureImageWithFilter:configuration:completionHandler:"), filter, config, block)
	})
	if err != nil {
		return nil, 0, err
	}
	defer releaseImage(result)
	img, err := rgba(window.ID, uintptr(result))
	return img, scale, err
}

func captureSCKDisplay(id uint32, display, excluded objc.ID, regionPixels image.Rectangle, showCursor bool) (*image.RGBA, error) {
	defer sckPool()()
	filter := objc.ID(objc.GetClass("SCContentFilter")).Send(objc.RegisterName("alloc"))
	filter = filter.Send(objc.RegisterName("initWithDisplay:excludingWindows:"), display, excluded)
	if filter == 0 {
		return nil, fmt.Errorf("screen: no content filter for display %d", id)
	}
	defer releaseObject(filter)
	config := objc.ID(objc.GetClass("SCStreamConfiguration")).Send(objc.RegisterName("new"))
	if config == 0 {
		return nil, fmt.Errorf("screen: no stream configuration for display %d", id)
	}
	defer releaseObject(config)

	scale := float64(objc.Send[float32](filter, objc.RegisterName("pointPixelScale")))
	fullW := int(math.Round(float64(objc.Send[int](display, objc.RegisterName("width"))) * scale))
	fullH := int(math.Round(float64(objc.Send[int](display, objc.RegisterName("height"))) * scale))
	if fullW <= 0 || fullH <= 0 {
		return nil, fmt.Errorf("screen: invalid ScreenCaptureKit size %dx%d for display %d", fullW, fullH, id)
	}
	width, height := fullW, fullH
	useRegion := !regionPixels.Empty() && objc.Send[bool](config, objc.RegisterName("respondsToSelector:"), objc.RegisterName("setSourceRect:"))
	if useRegion {
		clamped := regionPixels.Intersect(image.Rect(0, 0, fullW, fullH))
		if clamped.Empty() {
			return nil, fmt.Errorf("screen: invalid capture region %v for display %d", regionPixels, id)
		}
		srcRect := cgRect{
			X:      float64(clamped.Min.X) / scale,
			Y:      float64(clamped.Min.Y) / scale,
			Width:  float64(clamped.Dx()) / scale,
			Height: float64(clamped.Dy()) / scale,
		}
		objc.Send[struct{}](config, objc.RegisterName("setSourceRect:"), srcRect)
		width, height = clamped.Dx(), clamped.Dy()
	}
	config.Send(objc.RegisterName("setWidth:"), width)
	config.Send(objc.RegisterName("setHeight:"), height)
	config.Send(objc.RegisterName("setShowsCursor:"), showCursor)

	img, err := awaitSCK(fmt.Sprintf("capture display %d", id), retainImage, releaseImage, func(block objc.Block) {
		objc.ID(objc.GetClass("SCScreenshotManager")).Send(objc.RegisterName("captureImageWithFilter:configuration:completionHandler:"), filter, config, block)
	})
	if err != nil {
		return nil, err
	}
	defer releaseImage(img)
	if !useRegion {
		if gotWidth, gotHeight := int(cg.imageWidth(uintptr(img))), int(cg.imageHeight(uintptr(img))); gotWidth != width || gotHeight != height {
			return nil, fmt.Errorf("screen: display %d returned %dx%d, wanted %dx%d", id, gotWidth, gotHeight, width, height)
		}
	}
	out, err := rgba(id, uintptr(img))
	if err != nil {
		return nil, err
	}
	if !regionPixels.Empty() && !useRegion {
		clamped := regionPixels.Intersect(out.Rect)
		sub := image.NewRGBA(image.Rectangle{Max: clamped.Size()})
		for y := 0; y < clamped.Dy(); y++ {
			srcOff := (clamped.Min.Y+y-out.Rect.Min.Y)*out.Stride + (clamped.Min.X-out.Rect.Min.X)*4
			copy(sub.Pix[y*sub.Stride:y*sub.Stride+clamped.Dx()*4], out.Pix[srcOff:srcOff+clamped.Dx()*4])
		}
		return sub, nil
	}
	return out, nil
}

func retainObject(obj objc.ID) objc.ID { return obj.Send(objc.RegisterName("retain")) }
func releaseObject(obj objc.ID)        { obj.Send(objc.RegisterName("release")) }
func retainImage(img objc.ID) objc.ID  { return objc.ID(cg.imageRetain(uintptr(img))) }
func releaseImage(img objc.ID)         { cg.imageRelease(uintptr(img)) }

func sckPool() func() {
	runtime.LockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	return func() {
		pool.Send(objc.RegisterName("drain"))
		runtime.UnlockOSThread()
	}
}

type sckResult struct {
	value objc.ID
	err   error
}

func awaitSCK(operation string, retain func(objc.ID) objc.ID, release func(objc.ID), start func(objc.Block)) (objc.ID, error) {
	return awaitSCKFor(5*time.Second, operation, retain, release, start)
}

func awaitSCKFor(timeout time.Duration, operation string, retain func(objc.ID) objc.ID, release func(objc.ID), start func(objc.Block)) (objc.ID, error) {
	result := make(chan sckResult, 1)
	var mu sync.Mutex
	pending := true
	block := objc.NewBlock(func(_ objc.Block, value, failure objc.ID) {
		answer := sckResult{}
		switch {
		case failure != 0:
			answer.err = sckError(operation, failure)
		case value == 0:
			answer.err = fmt.Errorf("screen: ScreenCaptureKit %s returned no result", operation)
		default:
			answer.value = retain(value)
		}
		mu.Lock()
		if pending {
			pending = false
			result <- answer
			mu.Unlock()
			return
		}
		mu.Unlock()
		if answer.value != 0 {
			release(answer.value)
		}
	})
	defer block.Release()
	start(block)
	select {
	case answer := <-result:
		return answer.value, answer.err
	case <-time.After(timeout):
		mu.Lock()
		defer mu.Unlock()
		if !pending {
			answer := <-result
			return answer.value, answer.err
		}
		pending = false
		return 0, fmt.Errorf("screen: ScreenCaptureKit timed out trying to %s", operation)
	}
}

func sckError(operation string, failure objc.ID) error {
	domain := failure.Send(objc.RegisterName("domain"))
	code := objc.Send[int](failure, objc.RegisterName("code"))
	detail := bridge.String(uintptr(failure.Send(objc.RegisterName("localizedDescription"))))
	err := fmt.Errorf("screen: ScreenCaptureKit %s: %s (%s %d)", operation, detail, bridge.String(uintptr(domain)), code)
	if sckDenied(domain, code) {
		return fmt.Errorf("%w: %w", ErrDenied, err)
	}
	return err
}

func sckDenied(domain objc.ID, code int) bool {
	return code == sckUserDeclined && sckErrorDomain != 0 && objc.Send[bool](domain, objc.RegisterName("isEqualToString:"), objc.ID(sckErrorDomain))
}
