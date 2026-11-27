package screen

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
	"time"

	"github.com/ebitengine/purego/objc"
	"snipaste/internal/bridge"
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

func captureSCK(displays []Display) ([]Shot, error) {
	if err := loadSCK(); err != nil {
		return nil, err
	}
	defer sckPool()()
	content, err := awaitSCK("list displays", retainObject, releaseObject, func(block objc.Block) {
		objc.ID(objc.GetClass("SCShareableContent")).Send(objc.RegisterName("getShareableContentWithCompletionHandler:"), block)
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
	return captureBatch(displays, func(display Display) (*image.RGBA, error) {
		scDisplay := byID[display.ID]
		if scDisplay == 0 {
			return nil, fmt.Errorf("screen: display %d missing from ScreenCaptureKit", display.ID)
		}
		return captureSCKDisplay(display.ID, scDisplay)
	})
}

func captureSCKDisplay(id uint32, display objc.ID) (*image.RGBA, error) {
	defer sckPool()()
	empty := objc.ID(objc.GetClass("NSArray")).Send(objc.RegisterName("array"))
	filter := objc.ID(objc.GetClass("SCContentFilter")).Send(objc.RegisterName("alloc"))
	filter = filter.Send(objc.RegisterName("initWithDisplay:excludingWindows:"), display, empty)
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
	width := int(math.Round(float64(objc.Send[int](display, objc.RegisterName("width"))) * scale))
	height := int(math.Round(float64(objc.Send[int](display, objc.RegisterName("height"))) * scale))
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("screen: invalid ScreenCaptureKit size %dx%d for display %d", width, height, id)
	}
	config.Send(objc.RegisterName("setWidth:"), width)
	config.Send(objc.RegisterName("setHeight:"), height)
	config.Send(objc.RegisterName("setShowsCursor:"), false)

	img, err := awaitSCK(fmt.Sprintf("capture display %d", id), retainImage, releaseImage, func(block objc.Block) {
		objc.ID(objc.GetClass("SCScreenshotManager")).Send(objc.RegisterName("captureImageWithFilter:configuration:completionHandler:"), filter, config, block)
	})
	if err != nil {
		return nil, err
	}
	defer releaseImage(img)
	if gotWidth, gotHeight := int(cg.imageWidth(uintptr(img))), int(cg.imageHeight(uintptr(img))); gotWidth != width || gotHeight != height {
		return nil, fmt.Errorf("screen: display %d returned %dx%d, wanted %dx%d", id, gotWidth, gotHeight, width, height)
	}
	return rgba(id, uintptr(img))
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
