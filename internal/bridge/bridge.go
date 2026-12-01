//go:build darwin

// Package bridge calls the Objective-C runtime and Core Foundation from pure
// Go, without cgo: the little a screenshot tool needs to talk to AppKit and
// Vision, the framework that reads text in pictures.
//
// The calls are those of the runtime itself: a class is looked up by name, a
// selector is registered, and objc_msgSend carries the arguments. Nothing is
// typed beyond the shapes the callers use, and a wrong shape crashes the
// process as it would in C.
package bridge

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// unsafePointer turns a Go address into the pointer C calls take.
func unsafePointer[T any](p *T) unsafe.Pointer { return unsafe.Pointer(p) }

// Rect is a rectangle of the Core Graphics kind: CGRect, which is also NSRect.
type Rect struct {
	X, Y, Width, Height float64
}

// api holds the runtime's functions, bound once.
var api struct {
	once      sync.Once
	err       error
	class     func(name string) uintptr
	sel       func(name string) uintptr
	send      func(obj, sel uintptr) uintptr
	send1     func(obj, sel, a uintptr) uintptr
	send2     func(obj, sel, a, b uintptr) uintptr
	sendBool2 func(obj, sel, a, b uintptr) bool
	sendInt   func(obj, sel uintptr) int64
	sendRect  func(obj, sel uintptr) Rect

	cf struct {
		arrayCount  func(arr uintptr) int64
		arrayAt     func(arr uintptr, i int64) uintptr
		arrayCreate func(alloc, items uintptr, count int64, callbacks uintptr) uintptr
		dictGet     func(dict, key uintptr) uintptr
		number      func(num uintptr, kind int32, out uintptr) bool
		stringTo    func(alloc uintptr, bytes *byte, length int64, encoding uint32) uintptr
		stringGet   func(str uintptr, buf *byte, size int64, encoding uint32) bool
		stringLen   func(str uintptr) int64
		typeID      func(cf uintptr) uint64
		stringType  func() uint64
		release     func(cf uintptr)
		// callBacks is the address of kCFTypeArrayCallBacks, which makes
		// an array keep what it holds; the dictionary's callbacks do the
		// same for a dictionary's keys and values.
		callBacks  uintptr
		dictCreate func(alloc, keys, values uintptr, count int64, keyCB, valueCB uintptr) uintptr
		keyCBs     uintptr
		valueCBs   uintptr
	}
}

// The kinds and encodings of Core Foundation.
const (
	cfNumberDoubleType = 13
	cfStringUTF8       = 0x08000100
)

// load binds the runtime and Core Foundation, once.
func load() error {
	api.once.Do(func() {
		runtime, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			api.err = fmt.Errorf("bridge: load the Objective-C runtime: %w", err)
			return
		}
		for _, bind := range []struct {
			dst  any
			name string
		}{
			{&api.class, "objc_getClass"},
			{&api.sel, "sel_registerName"},
			{&api.send, "objc_msgSend"},
			{&api.send1, "objc_msgSend"},
			{&api.send2, "objc_msgSend"},
			{&api.sendBool2, "objc_msgSend"},
			{&api.sendInt, "objc_msgSend"},
			{&api.sendRect, "objc_msgSend"},
		} {
			sym, err := purego.Dlsym(runtime, bind.name)
			if err != nil {
				api.err = fmt.Errorf("bridge: %s: %w", bind.name, err)
				return
			}
			purego.RegisterFunc(bind.dst, sym)
		}
		core, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			api.err = fmt.Errorf("bridge: load CoreFoundation: %w", err)
			return
		}
		for _, bind := range []struct {
			dst  any
			name string
		}{
			{&api.cf.arrayCount, "CFArrayGetCount"},
			{&api.cf.arrayAt, "CFArrayGetValueAtIndex"},
			{&api.cf.arrayCreate, "CFArrayCreate"},
			{&api.cf.dictGet, "CFDictionaryGetValue"},
			{&api.cf.number, "CFNumberGetValue"},
			{&api.cf.stringTo, "CFStringCreateWithBytes"},
			{&api.cf.stringGet, "CFStringGetCString"},
			{&api.cf.stringLen, "CFStringGetLength"},
			{&api.cf.typeID, "CFGetTypeID"},
			{&api.cf.stringType, "CFStringGetTypeID"},
			{&api.cf.release, "CFRelease"},
			{&api.cf.dictCreate, "CFDictionaryCreate"},
		} {
			sym, err := purego.Dlsym(core, bind.name)
			if err != nil {
				api.err = fmt.Errorf("bridge: %s: %w", bind.name, err)
				return
			}
			purego.RegisterFunc(bind.dst, sym)
		}
		// The callbacks that make an array keep what it holds, as C passes
		// &kCFTypeArrayCallBacks.
		if sym, err := purego.Dlsym(core, "kCFTypeArrayCallBacks"); err == nil {
			api.cf.callBacks = sym
		}
		if sym, err := purego.Dlsym(core, "kCFTypeDictionaryKeyCallBacks"); err == nil {
			api.cf.keyCBs = sym
		}
		if sym, err := purego.Dlsym(core, "kCFTypeDictionaryValueCallBacks"); err == nil {
			api.cf.valueCBs = sym
		}
	})
	return api.err
}

// Load makes a framework's classes available, as a program that imports it
// would: "AppKit", "Vision".
func Load(framework string) error {
	if err := load(); err != nil {
		return err
	}
	path := "/System/Library/Frameworks/" + framework + ".framework/" + framework
	if _, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		return fmt.Errorf("bridge: load %s: %w", framework, err)
	}
	return nil
}

// Class returns the class of a name, 0 for none.
func Class(name string) uintptr {
	if load() != nil {
		return 0
	}
	return api.class(name)
}

// Sel returns the selector of a name.
func Sel(name string) uintptr {
	if load() != nil {
		return 0
	}
	return api.sel(name)
}

// Send sends a message with no argument.
func Send(obj, sel uintptr) uintptr {
	if load() != nil {
		return 0
	}
	return api.send(obj, sel)
}

// Send1 sends a message with one argument: a pointer, an integer, or a
// counted thing a selector takes as NSUInteger.
func Send1(obj, sel, a uintptr) uintptr {
	if load() != nil {
		return 0
	}
	return api.send1(obj, sel, a)
}

// Send2 sends a message with two arguments of a word each.
func Send2(obj, sel, a, b uintptr) uintptr {
	if load() != nil {
		return 0
	}
	return api.send2(obj, sel, a, b)
}

// SendBool2 sends a message with two arguments that answers yes or no, as
// performRequests:error: does.
func SendBool2(obj, sel, a, b uintptr) bool {
	if load() != nil {
		return false
	}
	return api.sendBool2(obj, sel, a, b)
}

// SendInt sends a message that answers an integer, as processIdentifier does.
func SendInt(obj, sel uintptr) int {
	if load() != nil {
		return 0
	}
	return int(api.sendInt(obj, sel))
}

// SendRect sends a message that answers a rectangle, as boundingBox does.
func SendRect(obj, sel uintptr) Rect {
	if load() != nil {
		return Rect{}
	}
	return api.sendRect(obj, sel)
}

// String returns the text of an NSString or a CFString, which are the same
// thing, and "" of anything else.
func String(str uintptr) string {
	if str == 0 || load() != nil {
		return ""
	}
	// An attribute of a control holds whatever type the control has, and
	// asking a number or a value for its characters raises an Objective-C
	// exception that aborts the process.
	if api.cf.typeID(str) != api.cf.stringType() {
		return ""
	}
	var small [1024]byte
	buf := small[:]
	if !api.cf.stringGet(str, &buf[0], int64(len(buf)), cfStringUTF8) {
		length := api.cf.stringLen(str)
		if length <= 0 || length > 1<<20 {
			return ""
		}
		buf = make([]byte, 3*length+1)
		if !api.cf.stringGet(str, &buf[0], int64(len(buf)), cfStringUTF8) {
			return ""
		}
	}
	n := 0
	for n < len(buf) && buf[n] != 0 {
		n++
	}
	return string(buf[:n])
}

// NewString returns an NSString of a Go string, for the caller to release.
func NewString(s string) uintptr {
	if load() != nil {
		return 0
	}
	bytes := []byte(s)
	var p *byte
	if len(bytes) > 0 {
		p = &bytes[0]
	}
	return api.cf.stringTo(0, p, int64(len(bytes)), cfStringUTF8)
}

// NewArray returns an NSArray of the objects given, for the caller to
// release.
func NewArray(objs ...uintptr) uintptr {
	if load() != nil {
		return 0
	}
	if len(objs) == 0 {
		return api.cf.arrayCreate(0, 0, 0, api.cf.callBacks)
	}
	return api.cf.arrayCreate(0, uintptr(unsafePointer(&objs[0])), int64(len(objs)), api.cf.callBacks)
}

// Dictionary returns a CFDictionary of the pairs given, keys and values in
// turn, which keeps what it holds: the caller releases it.
func Dictionary(pairs ...uintptr) uintptr {
	if load() != nil || len(pairs) < 2 || len(pairs)%2 != 0 {
		return 0
	}
	keys := make([]uintptr, 0, len(pairs)/2)
	values := make([]uintptr, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		keys = append(keys, pairs[i])
		values = append(values, pairs[i+1])
	}
	return api.cf.dictCreate(0, uintptr(unsafePointer(&keys[0])), uintptr(unsafePointer(&values[0])), int64(len(keys)), api.cf.keyCBs, api.cf.valueCBs)
}

// Items returns what an NSArray or a CFArray holds.
func Items(arr uintptr) []uintptr {
	if arr == 0 || load() != nil {
		return nil
	}
	n := api.cf.arrayCount(arr)
	if n <= 0 {
		return nil
	}
	out := make([]uintptr, n)
	for i := int64(0); i < n; i++ {
		out[i] = api.cf.arrayAt(arr, i)
	}
	return out
}

// Data returns an NSData of the bytes given, for the caller to release.
func Data(bytes []byte) uintptr {
	if load() != nil {
		return 0
	}
	var p uintptr
	if len(bytes) > 0 {
		p = uintptr(unsafePointer(&bytes[0]))
	}
	data := Send(Class("NSData"), Sel("alloc"))
	return Send2(data, Sel("initWithBytes:length:"), p, uintptr(len(bytes)))
}

// Release lets go of a Core Foundation object.
func Release(cf uintptr) {
	if cf == 0 || load() != nil {
		return
	}
	api.cf.release(cf)
}

// Number returns the number of a number object.
func Number(num uintptr) float64 {
	if num == 0 || load() != nil {
		return 0
	}
	var d float64
	if !api.cf.number(num, cfNumberDoubleType, uintptr(unsafePointer(&d))) {
		return 0
	}
	return d
}

// DictGet returns what a dictionary holds for a key.
func DictGet(dict, key uintptr) uintptr {
	if dict == 0 || key == 0 || load() != nil {
		return 0
	}
	return api.cf.dictGet(dict, key)
}

// Symbol returns the address of a symbol a framework exports, for the
// structs and functions a C call takes by address, where Key returns what a
// symbol holds.
func Symbol(framework, name string) uintptr {
	if load() != nil {
		return 0
	}
	path := "/System/Library/Frameworks/" + framework + ".framework/" + framework
	lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0
	}
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		return 0
	}
	return sym
}

// Key returns the value of a Core Foundation string the framework keeps, as
// kCGWindowName: the symbol is the address of the variable holding it.
func Key(framework, name string) uintptr {
	if load() != nil {
		return 0
	}
	path := "/System/Library/Frameworks/" + framework + ".framework/" + framework
	lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0
	}
	sym, err := purego.Dlsym(lib, name)
	if err != nil {
		return 0
	}
	return **(**uintptr)(unsafePointer(&sym))
}
