//go:build windows

package ort

import (
	"fmt"
	"syscall"
	"unsafe"
)

func loadLibrary(path string) (uintptr, error) {
	handle, err := syscall.LoadLibrary(path)
	if err != nil {
		return 0, fmt.Errorf("ort: LoadLibrary %s: %w", path, err)
	}
	return uintptr(handle), nil
}

func closeLibrary(handle uintptr) {
	if handle != 0 {
		_ = syscall.FreeLibrary(syscall.Handle(handle))
	}
}

func findSymbol(handle uintptr, name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(handle), name)
}

func stringToPathPtr(s string) (unsafe.Pointer, any, error) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return nil, nil, err
	}
	return unsafe.Pointer(&u16[0]), u16, nil
}
