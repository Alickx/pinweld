package screen

import (
	"image"
	"math"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"golang.org/x/image/draw"
	"pinweld/internal/bridge"
)

type cgPoint struct{ X, Y float64 }

type pointerImage struct {
	image        *image.RGBA
	origin, size cgPoint
}

var pointerAPI struct {
	event    func(uintptr) uintptr
	location func(uintptr) cgPoint
	warp     func(cgPoint) int32
}

var loadPointer = sync.OnceValue(func() bool {
	if bridge.Load("AppKit") != nil {
		return false
	}
	event := bridge.Symbol("CoreGraphics", "CGEventCreate")
	location := bridge.Symbol("CoreGraphics", "CGEventGetLocation")
	if event == 0 || location == 0 {
		return false
	}
	purego.RegisterFunc(&pointerAPI.event, event)
	purego.RegisterFunc(&pointerAPI.location, location)
	return true
})

var loadWarp = sync.OnceValue(func() bool {
	symbol := bridge.Symbol("CoreGraphics", "CGWarpMouseCursorPosition")
	if symbol == 0 {
		return false
	}
	purego.RegisterFunc(&pointerAPI.warp, symbol)
	return true
})

func WarpCursor(x, y float64) bool { return loadWarp() && pointerAPI.warp(cgPoint{X: x, Y: y}) == 0 }

func pointerLocation() (cgPoint, bool) {
	if !loadPointer() {
		return cgPoint{}, false
	}
	event := pointerAPI.event(0)
	if event == 0 {
		return cgPoint{}, false
	}
	at := pointerAPI.location(event)
	bridge.Release(event)
	return at, true
}

func capturePointer() pointerImage {
	at, ok := pointerLocation()
	if !ok {
		return pointerImage{}
	}
	defer sckPool()()
	class := objc.ID(objc.GetClass("NSCursor"))
	selector := objc.RegisterName("currentSystemCursor")
	if !objc.Send[bool](class, objc.RegisterName("respondsToSelector:"), selector) {
		return pointerImage{}
	}
	cursor := class.Send(selector)
	if cursor == 0 {
		return pointerImage{}
	}
	asset := cursor.Send(objc.RegisterName("image"))
	size := objc.Send[cgPoint](asset, objc.RegisterName("size"))
	hot := objc.Send[cgPoint](cursor, objc.RegisterName("hotSpot"))
	bitmap := asset.Send(objc.RegisterName("CGImageForProposedRect:context:hints:"), uintptr(0), uintptr(0), uintptr(0))
	if bitmap == 0 || size.X <= 0 || size.Y <= 0 {
		return pointerImage{}
	}
	img, _ := rgba(0, uintptr(bitmap))
	return pointerImage{image: img, size: size, origin: cgPoint{X: at.X - hot.X, Y: at.Y - hot.Y}}
}

func (p pointerImage) draw(shot Shot) {
	from := shot.Display.Bounds.Min
	scale := shot.Display.Scale
	x := int(math.Round((p.origin.X - float64(from.X)) * scale))
	y := int(math.Round((p.origin.Y - float64(from.Y)) * scale))
	rect := image.Rect(x, y, x+int(math.Round(p.size.X*scale)), y+int(math.Round(p.size.Y*scale)))
	if rect.Overlaps(shot.Image.Bounds()) {
		draw.BiLinear.Scale(shot.Image, rect, p.image, p.image.Bounds(), draw.Over, nil)
	}
}
