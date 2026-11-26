//go:build darwin

package screen

import (
	"fmt"
	"image"
	"math"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// cfAPI holds the Core Foundation functions the window list needs, and the
// keys of its entries, bound once.
type cfAPI struct {
	once               sync.Once
	err                error
	arrayCount         func(arr uintptr) int64
	arrayAt            func(arr uintptr, i int64) uintptr
	dictGet            func(dict, key uintptr) uintptr
	numberGetValue     func(num uintptr, kind int32, out unsafe.Pointer) bool
	stringGetCString   func(str uintptr, buf *byte, size int64, encoding uint32) bool
	release            func(cf uintptr)
	rectFromDictionary func(dict uintptr, r *cgRect) bool
	windowList         func(option uint32, relative uint32) uintptr
	// The keys of the entries of a window list.
	windowNumber, ownerPID, ownerName, windowName, windowBounds, windowLayer, windowAlpha uintptr
}

// The number types and the string encoding of Core Foundation.
const (
	cfNumberDoubleType = 13
	cfStringUTF8       = 0x08000100
)

// The options of a window list: kCGWindowListOptionOnScreenOnly and
// kCGWindowListExcludeDesktopElements.
const (
	cgWindowListOnScreenOnly        = 1 << 0
	cgWindowListExcludeDesktopParts = 1 << 4
)

var cf cfAPI

// loadWindows binds Core Foundation and Core Graphics, once.
func loadWindows() error {
	cf.once.Do(func() {
		cgLib, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cf.err = fmt.Errorf("screen: load CoreGraphics: %w", err)
			return
		}
		cfLib, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			cf.err = fmt.Errorf("screen: load CoreFoundation: %w", err)
			return
		}
		for _, bind := range []struct {
			dst  any
			lib  uintptr
			name string
		}{
			{&cf.arrayCount, cfLib, "CFArrayGetCount"},
			{&cf.arrayAt, cfLib, "CFArrayGetValueAtIndex"},
			{&cf.dictGet, cfLib, "CFDictionaryGetValue"},
			{&cf.numberGetValue, cfLib, "CFNumberGetValue"},
			{&cf.stringGetCString, cfLib, "CFStringGetCString"},
			{&cf.release, cfLib, "CFRelease"},
			{&cf.rectFromDictionary, cgLib, "CGRectMakeWithDictionaryRepresentation"},
			{&cf.windowList, cgLib, "CGWindowListCopyWindowInfo"},
		} {
			sym, err := purego.Dlsym(bind.lib, bind.name)
			if err != nil {
				cf.err = fmt.Errorf("screen: %s: %w", bind.name, err)
				return
			}
			purego.RegisterFunc(bind.dst, sym)
		}
		// Each key is a Core Foundation string the framework keeps: the
		// symbol is the address of the variable holding its reference.
		key := func(name string) uintptr {
			sym, err := purego.Dlsym(cgLib, name)
			if err != nil {
				return 0
			}
			return **(**uintptr)(unsafe.Pointer(&sym))
		}
		cf.windowNumber = key("kCGWindowNumber")
		cf.ownerPID = key("kCGWindowOwnerPID")
		cf.ownerName = key("kCGWindowOwnerName")
		cf.windowName = key("kCGWindowName")
		cf.windowBounds = key("kCGWindowBounds")
		cf.windowLayer = key("kCGWindowLayer")
		cf.windowAlpha = key("kCGWindowAlpha")
	})
	return cf.err
}

// windows lists the windows on screen, topmost first.
func windows() ([]Window, error) {
	if err := loadWindows(); err != nil {
		return nil, err
	}
	list := cf.windowList(cgWindowListOnScreenOnly|cgWindowListExcludeDesktopParts, 0)
	if list == 0 {
		return nil, fmt.Errorf("screen: the window server gave no window list")
	}
	defer cf.release(list)
	n := cf.arrayCount(list)
	out := make([]Window, 0, n)
	for i := int64(0); i < n; i++ {
		dict := cf.arrayAt(list, i)
		if dict == 0 {
			continue
		}
		w := Window{
			ID:    uint32(cf.number(dict, cf.windowNumber)),
			PID:   int(cf.number(dict, cf.ownerPID)),
			Owner: cf.str(dict, cf.ownerName),
			Title: cf.str(dict, cf.windowName),
			Layer: int(cf.number(dict, cf.windowLayer)),
			Alpha: cf.number(dict, cf.windowAlpha),
		}
		if rect := cf.dictGet(dict, cf.windowBounds); rect != 0 {
			var r cgRect
			if cf.rectFromDictionary(rect, &r) && r.Width > 1 && r.Height > 1 {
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

// number reads a number of a window list entry.
func (c *cfAPI) number(dict, key uintptr) float64 {
	v := c.dictGet(dict, key)
	if v == 0 {
		return 0
	}
	var d float64
	if !c.numberGetValue(v, cfNumberDoubleType, unsafe.Pointer(&d)) {
		return 0
	}
	return d
}

// str reads a string of a window list entry, "" when it has none.
func (c *cfAPI) str(dict, key uintptr) string {
	v := c.dictGet(dict, key)
	if v == 0 {
		return ""
	}
	var buf [512]byte
	if !c.stringGetCString(v, &buf[0], int64(len(buf)), cfStringUTF8) {
		return ""
	}
	n := 0
	for n < len(buf) && buf[n] != 0 {
		n++
	}
	return string(buf[:n])
}
