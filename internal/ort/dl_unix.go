//go:build darwin || linux

package ort

import (
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego"
)

func loadLibrary(path string) (uintptr, error) {
	handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0, fmt.Errorf("ort: dlopen %s: %w", path, err)
	}
	return handle, nil
}

func closeLibrary(handle uintptr) {
	if handle != 0 {
		_ = purego.Dlclose(handle)
	}
}

func findSymbol(handle uintptr, name string) (uintptr, error) {
	return purego.Dlsym(handle, name)
}

func stringToPathPtr(s string) (unsafe.Pointer, any, error) {
	b := append([]byte(s), 0)
	return unsafe.Pointer(&b[0]), b, nil
}
