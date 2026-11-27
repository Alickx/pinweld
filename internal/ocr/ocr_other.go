//go:build !darwin && !windows

package ocr

// errUnavailable is what recognizePNG returns without the framework.
var errUnavailable = ErrUnavailable

// recognizePNG reads the text of PNG data.
func recognizePNG([]byte, string, bool, bool, bool) (Result, error) { return Result{}, errUnavailable }
