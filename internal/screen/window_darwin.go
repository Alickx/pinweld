//go:build darwin

package screen

import (
	"fmt"
	"image"
	"math"
	"sync"

	"github.com/ebitengine/purego"
	"snipaste/internal/bridge"
)

// cgWindows holds the two Core Graphics calls the window list needs, and the
// keys of its entries, bound once. The list and its entries are read through
// internal/bridge, as the rest of the app reads Core Foundation.
var cgWindows struct {
	once               sync.Once
	err                error
	windowList         func(option uint32, relative uint32) uintptr
	rectFromDictionary func(dict uintptr, r *cgRect) bool
	// The keys of the entries of a window list.
	windowNumber, ownerPID, ownerName, windowName, windowBounds, windowLayer, windowAlpha uintptr
}

// The options of a window list: kCGWindowListOptionOnScreenOnly and
// kCGWindowListExcludeDesktopElements.
const (
	cgWindowListOnScreenOnly        = 1 << 0
	cgWindowListExcludeDesktopParts = 1 << 4
)

// loadWindows binds Core Graphics, once.
func loadWindows() error {
	cgWindows.once.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cgWindows.err = fmt.Errorf("screen: load CoreGraphics: %w", err)
			return
		}
		for _, bind := range []struct {
			dst  any
			name string
		}{
			{&cgWindows.windowList, "CGWindowListCopyWindowInfo"},
			{&cgWindows.rectFromDictionary, "CGRectMakeWithDictionaryRepresentation"},
		} {
			sym, err := purego.Dlsym(lib, bind.name)
			if err != nil {
				cgWindows.err = fmt.Errorf("screen: %s: %w", bind.name, err)
				return
			}
			purego.RegisterFunc(bind.dst, sym)
		}
		cgWindows.windowNumber = bridge.Key("CoreGraphics", "kCGWindowNumber")
		cgWindows.ownerPID = bridge.Key("CoreGraphics", "kCGWindowOwnerPID")
		cgWindows.ownerName = bridge.Key("CoreGraphics", "kCGWindowOwnerName")
		cgWindows.windowName = bridge.Key("CoreGraphics", "kCGWindowName")
		cgWindows.windowBounds = bridge.Key("CoreGraphics", "kCGWindowBounds")
		cgWindows.windowLayer = bridge.Key("CoreGraphics", "kCGWindowLayer")
		cgWindows.windowAlpha = bridge.Key("CoreGraphics", "kCGWindowAlpha")
	})
	return cgWindows.err
}

// windows lists the windows on screen, topmost first.
func windows() ([]Window, error) {
	if err := loadWindows(); err != nil {
		return nil, err
	}
	list := cgWindows.windowList(cgWindowListOnScreenOnly|cgWindowListExcludeDesktopParts, 0)
	if list == 0 {
		return nil, fmt.Errorf("screen: the window server gave no window list")
	}
	defer bridge.Release(list)
	items := bridge.Items(list)
	out := make([]Window, 0, len(items))
	for _, dict := range items {
		if dict == 0 {
			continue
		}
		w := Window{
			ID:    uint32(bridge.Number(bridge.DictGet(dict, cgWindows.windowNumber))),
			PID:   int(bridge.Number(bridge.DictGet(dict, cgWindows.ownerPID))),
			Owner: bridge.String(bridge.DictGet(dict, cgWindows.ownerName)),
			Title: bridge.String(bridge.DictGet(dict, cgWindows.windowName)),
			Layer: int(bridge.Number(bridge.DictGet(dict, cgWindows.windowLayer))),
			Alpha: bridge.Number(bridge.DictGet(dict, cgWindows.windowAlpha)),
		}
		if rect := bridge.DictGet(dict, cgWindows.windowBounds); rect != 0 {
			var r cgRect
			if cgWindows.rectFromDictionary(rect, &r) && r.Width > 1 && r.Height > 1 {
				w.Bounds = image.Rect(
					int(math.Round(r.X)), int(math.Round(r.Y)),
					int(math.Round(r.X+r.Width)), int(math.Round(r.Y+r.Height)),
				)
			}
		}
		if w.Bounds.Empty() {
			continue
		}
		out = append(out, w)
	}
	return out, nil
}
