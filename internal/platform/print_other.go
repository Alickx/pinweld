//go:build !darwin

package platform

import "errors"

// PrintPDF reports that printing is unsupported on this platform.
func PrintPDF([]byte) error { return errors.New("打印仅支持 macOS") }
