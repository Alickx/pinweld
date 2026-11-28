//go:build !darwin

package platform

import "errors"

// PrintSupported reports whether native PDF printing is supported on this platform.
func PrintSupported() bool { return false }

// PrintPDF reports that printing is unsupported on this platform.
func PrintPDF([]byte) error { return errors.New("打印仅支持 macOS") }
