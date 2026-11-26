//go:build darwin

package screen

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

// objc holds the runtime calls that find the app in front, bound once.
var objc struct {
	once     sync.Once
	err      error
	class    func(name string) uintptr
	selector func(name string) uintptr
	send     func(obj, sel uintptr) uintptr
	sendInt  func(obj, sel uintptr) int32
}

// loadObjC binds the Objective-C runtime and AppKit, once.
func loadObjC() error {
	objc.once.Do(func() {
		runtime, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			objc.err = fmt.Errorf("screen: load the Objective-C runtime: %w", err)
			return
		}
		// AppKit gives the classes; the runtime gives the messages.
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			objc.err = fmt.Errorf("screen: load AppKit: %w", err)
			return
		}
		for _, bind := range []struct {
			dst  any
			name string
		}{
			{&objc.class, "objc_getClass"},
			{&objc.selector, "sel_registerName"},
			{&objc.send, "objc_msgSend"},
			{&objc.sendInt, "objc_msgSend"},
		} {
			sym, err := purego.Dlsym(runtime, bind.name)
			if err != nil {
				objc.err = fmt.Errorf("screen: %s: %w", bind.name, err)
				return
			}
			purego.RegisterFunc(bind.dst, sym)
		}
	})
	return objc.err
}

// FrontmostPID returns the process of the app in front, as the user sees it.
// The app of a screenshot tool never comes in front: its panels take the
// keyboard without activating it.
func frontmostPID() int {
	if err := loadObjC(); err != nil {
		return 0
	}
	workspace := objc.send(objc.class("NSWorkspace"), objc.selector("sharedWorkspace"))
	if workspace == 0 {
		return 0
	}
	app := objc.send(workspace, objc.selector("frontmostApplication"))
	if app == 0 {
		return 0
	}
	return int(objc.sendInt(app, objc.selector("processIdentifier")))
}
