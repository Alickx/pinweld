//go:build darwin

package ax

import (
	"fmt"
	"image"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"pinweld/internal/bridge"
)

// axAPI holds the accessibility functions the package calls, bound once.
var axAPI struct {
	once               sync.Once
	err                error
	createApplication  func(int32) uintptr
	elementAt          func(system uintptr, x, y float32, out *uintptr) int32
	copyAttribute      func(element, attribute uintptr, out *uintptr) int32
	setMessagingTime   func(element uintptr, seconds float32) int32
	valueGet           func(value uintptr, kind int32, out unsafe.Pointer) uint8
	trusted            func() uint8
	trustedWithOptions func(options uintptr) uint8
}

// The kinds of AXValue the package reads: a CGPoint and a CGSize.
const (
	axValueCGPoint = 1
	axValueCGSize  = 2
)

// load binds the accessibility API, which ApplicationServices re-exports,
// once.
func load() error {
	axAPI.once.Do(func() {
		lib, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			axAPI.err = fmt.Errorf("ax: load ApplicationServices: %w", err)
			return
		}
		for _, bind := range []struct {
			dst  any
			name string
			opt  bool
		}{
			{&axAPI.createApplication, "AXUIElementCreateApplication", false},
			{&axAPI.elementAt, "AXUIElementCopyElementAtPosition", false},
			{&axAPI.copyAttribute, "AXUIElementCopyAttributeValue", false},
			{&axAPI.setMessagingTime, "AXUIElementSetMessagingTimeout", true},
			{&axAPI.valueGet, "AXValueGetValue", false},
			{&axAPI.trusted, "AXIsProcessTrusted", true},
			{&axAPI.trustedWithOptions, "AXIsProcessTrustedWithOptions", true},
		} {
			sym, err := purego.Dlsym(lib, bind.name)
			if err != nil {
				if bind.opt {
					continue
				}
				axAPI.err = fmt.Errorf("ax: %s: %w", bind.name, err)
				return
			}
			purego.RegisterFunc(bind.dst, sym)
		}
	})
	return axAPI.err
}

// supported reports that macOS provides the AXUIElement accessibility API.
func supported() bool { return true }

// authorized reports whether the app may read the tree, without asking.
func authorized() bool {
	if err := load(); err != nil || axAPI.trusted == nil {
		return false
	}
	return axAPI.trusted() != 0
}

// request asks for the permission with the system's prompt, which lists the
// app in System Settings → Privacy & Security → Accessibility.
func request() bool {
	if err := load(); err != nil {
		return false
	}
	if authorized() {
		return true
	}
	if axAPI.trustedWithOptions == nil {
		return false
	}
	prompt := bridge.Key("ApplicationServices", "kAXTrustedCheckOptionPrompt")
	yes := bridge.Key("CoreFoundation", "kCFBooleanTrue")
	if prompt == 0 || yes == 0 {
		return false
	}
	options := bridge.Dictionary(prompt, yes)
	if options == 0 {
		return false
	}
	defer bridge.Release(options)
	return axAPI.trustedWithOptions(options) != 0
}

func pathAt(pid, x, y int, parents bool) []Element {
	if err := load(); err != nil || !authorized() || pid <= 0 {
		return nil
	}
	application := axAPI.createApplication(int32(pid))
	if application == 0 {
		return nil
	}
	defer bridge.Release(application)
	// A window of an app that does not answer must not hold the capture:
	// the API gives up on it after this long.
	if axAPI.setMessagingTime != nil {
		axAPI.setMessagingTime(application, 0.25)
	}
	var element uintptr
	if axAPI.elementAt(application, float32(x), float32(y), &element) != 0 || element == 0 {
		return nil
	}
	var path []Element
	for depth := 0; element != 0; depth++ {
		entry := readElement(element, depth == 0)
		if !entry.Bounds.Empty() {
			path = append(path, entry)
		}
		var parent uintptr
		if parents && depth < 15 && entry.Role != "AXWindow" && entry.Role != "AXApplication" {
			parent = attribute(element, "AXParent")
		}
		bridge.Release(element)
		element = parent
	}
	return path
}

func readElement(element uintptr, leaf bool) Element {
	if axAPI.setMessagingTime != nil {
		axAPI.setMessagingTime(element, 0.25)
	}
	out := Element{
		Role:      attributeString(element, "AXRole"),
		RoleLabel: attributeString(element, "AXRoleDescription"),
	}
	names := []string{"AXTitle", "AXDescription"}
	if leaf {
		names = append(names, "AXValue", "AXPlaceholderValue")
	}
	for _, name := range names {
		if out.Title = attributeString(element, name); out.Title != "" {
			break
		}
	}
	if bounds, ok := elementBounds(element); ok {
		out.Bounds = bounds
	}
	return out
}

// attribute reads one attribute of an element, which the caller releases.
func attribute(element uintptr, name string) uintptr {
	key := bridge.NewString(name)
	if key == 0 {
		return 0
	}
	defer bridge.Release(key)
	var value uintptr
	if axAPI.copyAttribute(element, key, &value) != 0 {
		return 0
	}
	return value
}

// attributeString reads one attribute of an element as text, "" when it has
// none or is not text.
func attributeString(element uintptr, name string) string {
	value := attribute(element, name)
	if value == 0 {
		return ""
	}
	defer bridge.Release(value)
	return bridge.String(value)
}

// elementBounds reads where an element is, in points in screen coordinates.
func elementBounds(element uintptr) (image.Rectangle, bool) {
	position, size := attribute(element, "AXPosition"), attribute(element, "AXSize")
	if position == 0 || size == 0 {
		if position != 0 {
			bridge.Release(position)
		}
		if size != 0 {
			bridge.Release(size)
		}
		return image.Rectangle{}, false
	}
	defer bridge.Release(position)
	defer bridge.Release(size)
	var p struct{ X, Y float64 }
	var s struct{ W, H float64 }
	if axAPI.valueGet(position, axValueCGPoint, unsafe.Pointer(&p)) == 0 ||
		axAPI.valueGet(size, axValueCGSize, unsafe.Pointer(&s)) == 0 {
		return image.Rectangle{}, false
	}
	if s.W <= 0 || s.H <= 0 {
		return image.Rectangle{}, false
	}
	return image.Rect(
		int(roundFloat(p.X)), int(roundFloat(p.Y)),
		int(roundFloat(p.X+s.W)), int(roundFloat(p.Y+s.H)),
	), true
}

// roundFloat rounds v to the nearest whole number.
func roundFloat(v float64) float64 {
	if v < 0 {
		return -float64(int(-v + 0.5))
	}
	return float64(int(v + 0.5))
}
