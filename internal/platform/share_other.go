//go:build !darwin

package platform

import "errors"

// ShareFile reports that AirDrop sharing is unsupported on this platform.
func ShareFile(string) error { return errors.New("AirDrop 仅在 macOS 可用") }
