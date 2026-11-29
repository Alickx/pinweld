package screen

import (
	"errors"
	"image"
	"sync"

	"github.com/ebitengine/purego"
	"pinweld/internal/bridge"
)

var scrollEvents struct {
	allowed func() bool
	create  func(uintptr, uint32, uint32, int32, int32, int32) uintptr
	locate  func(uintptr, cgPoint)
	post    func(uint32, uintptr)
}

var loadScrollEvents = sync.OnceValue(func() bool {
	allowed := bridge.Symbol("CoreGraphics", "CGPreflightPostEventAccess")
	create := bridge.Symbol("CoreGraphics", "CGEventCreateScrollWheelEvent2")
	locate := bridge.Symbol("CoreGraphics", "CGEventSetLocation")
	post := bridge.Symbol("CoreGraphics", "CGEventPost")
	if allowed == 0 || create == 0 || locate == 0 || post == 0 {
		return false
	}
	purego.RegisterFunc(&scrollEvents.allowed, allowed)
	purego.RegisterFunc(&scrollEvents.create, create)
	purego.RegisterFunc(&scrollEvents.locate, locate)
	purego.RegisterFunc(&scrollEvents.post, post)
	return true
})

func scrollAt(at image.Point, dx, dy int) error {
	if !loadScrollEvents() {
		return ErrUnsupported
	}
	if !scrollEvents.allowed() {
		return ErrScrollPermission
	}
	const (
		pixelUnit  = 0
		sessionTap = 1
	)
	// Quartz offsets have the opposite sign from the direction the page moves.
	event := scrollEvents.create(0, pixelUnit, 2, int32(-dy), int32(-dx), 0)
	if event == 0 {
		return errors.New("无法向选区发送滚动事件")
	}
	defer bridge.Release(event)
	target := cgPoint{X: float64(at.X), Y: float64(at.Y)}
	position, restore := pointerLocation()
	scrollEvents.locate(event, target)
	// Let WindowServer resolve the window under the event. Posting to an
	// application PID alone does not route a wheel event to Chrome's page.
	scrollEvents.post(sessionTap, event)
	// WindowServer moves the cursor to the event location. Put it back so
	// the capture controls remain reachable while the page is scrolling.
	if restore && position != target {
		WarpCursor(position.X, position.Y)
	}
	return nil
}
