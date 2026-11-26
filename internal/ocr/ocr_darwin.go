//go:build darwin

package ocr

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"snipaste/internal/bridge"
)

var (
	loadOnce sync.Once
	loadErr  error
)

// errUnavailable is what recognizePNG returns without the framework.
var errUnavailable = ErrUnavailable

// recognizePNG reads the text of PNG data with Vision.
func recognizePNG(data []byte) (string, error) {
	loadOnce.Do(func() {
		if err := bridge.Load("Vision"); err != nil {
			loadErr = fmt.Errorf("ocr: %w", err)
			return
		}
		if bridge.Class("VNRecognizeTextRequest") == 0 || bridge.Class("VNImageRequestHandler") == 0 {
			loadErr = errUnavailable
		}
	})
	if loadErr != nil {
		return "", loadErr
	}

	// Everything Vision makes is autoreleased: one pool for the call.
	pool := bridge.Send(bridge.Send(bridge.Class("NSAutoreleasePool"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Send(pool, bridge.Sel("drain"))

	image := bridge.Data(data)
	defer bridge.Release(image)
	options := bridge.Send(bridge.Send(bridge.Class("NSDictionary"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Release(options)

	handler := bridge.Send(bridge.Class("VNImageRequestHandler"), bridge.Sel("alloc"))
	handler = bridge.Send2(handler, bridge.Sel("initWithData:options:"), image, options)
	if handler == 0 {
		return "", errors.New("ocr: the picture could not be read")
	}
	defer bridge.Release(handler)

	request := bridge.Send(bridge.Send(bridge.Class("VNRecognizeTextRequest"), bridge.Sel("alloc")), bridge.Sel("init"))
	if request == 0 {
		return "", errUnavailable
	}
	defer bridge.Release(request)
	// 0 is the accurate level, 1 the fast one.
	bridge.Send1(request, bridge.Sel("setRecognitionLevel:"), 0)
	// The languages the user is likeliest to photograph, in the order the
	// framework tries them; it reads what it knows and says nothing of the
	// rest.
	var langs []uintptr
	for _, tag := range []string{"zh-Hans", "zh-Hant", "en-US", "ja-JP", "ko-KR"} {
		s := bridge.NewString(tag)
		if s != 0 {
			langs = append(langs, s)
		}
	}
	array := bridge.NewArray(langs...)
	for _, s := range langs {
		bridge.Release(s)
	}
	if array != 0 {
		bridge.Send1(request, bridge.Sel("setRecognitionLanguages:"), array)
		bridge.Release(array)
	}

	requests := bridge.NewArray(request)
	defer bridge.Release(requests)
	var errPtr uintptr
	if !bridge.SendBool2(handler, bridge.Sel("performRequests:error:"), requests, uintptr(unsafe.Pointer(&errPtr))) {
		if errPtr != 0 {
			// An NSError, whose description is the string to show.
			return "", fmt.Errorf("ocr: %s", bridge.String(bridge.Send(errPtr, bridge.Sel("localizedDescription"))))
		}
		return "", errors.New("ocr: the picture could not be read")
	}

	var lines []line
	for _, obs := range bridge.Items(bridge.Send(request, bridge.Sel("results"))) {
		if obs == 0 {
			continue
		}
		cands := bridge.Items(bridge.Send1(obs, bridge.Sel("topCandidates:"), 1))
		if len(cands) == 0 {
			continue
		}
		text := bridge.String(bridge.Send(cands[0], bridge.Sel("string")))
		if text == "" {
			continue
		}
		box := bridge.SendRect(obs, bridge.Sel("boundingBox"))
		lines = append(lines, line{text: text, x: box.X, y: box.Y, w: box.Width, h: box.Height})
	}
	return joinLines(lines), nil
}
