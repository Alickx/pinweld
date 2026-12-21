//go:build !darwin && !windows

package ocr

import "image"

// SystemSupported reports whether this platform provides a built-in OCR engine.
func SystemSupported() bool { return false }

// BarcodeSupported reports whether barcode / QR detection is available.
func BarcodeSupported() bool { return false }

// FaceSupported reports whether face detection is available for privacy redaction.
func FaceSupported() bool { return false }

// ObjectSupported reports whether object saliency detection is available for smart erase.
func ObjectSupported() bool { return false }

// errUnavailable is what recognizePNG returns without the framework.
var errUnavailable = ErrUnavailable

func recognizeImage(image.Image, string, recognitionRequest) (Result, error) {
	return Result{}, errUnavailable
}

// recognizePNG reads the text of PNG data.
func recognizePNG([]byte, string, recognitionRequest) (Result, error) {
	return Result{}, errUnavailable
}
