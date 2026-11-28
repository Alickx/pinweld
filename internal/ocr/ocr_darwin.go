//go:build darwin

package ocr

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"pinweld/internal/bridge"
)

var (
	loadOnce sync.Once
	loadErr  error
)

// SystemSupported reports whether this platform provides a built-in OCR engine.
func SystemSupported() bool { return true }

// BarcodeSupported reports whether barcode / QR detection is available.
func BarcodeSupported() bool { return true }

// FaceSupported reports whether face detection is available for privacy redaction.
func FaceSupported() bool { return true }

// ObjectSupported reports whether object saliency detection is available for smart erase.
func ObjectSupported() bool { return true }

// errUnavailable is what recognizePNG returns without the framework.
var errUnavailable = ErrUnavailable

// recognizePNG reads the text of PNG data with Vision.
func recognizePNG(data []byte, language string, codes, faces, objects bool) (Result, error) {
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
		return Result{}, loadErr
	}

	// Everything Vision makes is autoreleased: one pool for the call.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := bridge.Send(bridge.Send(bridge.Class("NSAutoreleasePool"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Send(pool, bridge.Sel("drain"))

	image := bridge.Data(data)
	defer bridge.Release(image)
	options := bridge.Send(bridge.Send(bridge.Class("NSDictionary"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Release(options)

	handler := bridge.Send(bridge.Class("VNImageRequestHandler"), bridge.Sel("alloc"))
	handler = bridge.Send2(handler, bridge.Sel("initWithData:options:"), image, options)
	if handler == 0 {
		return Result{}, errors.New("ocr: the picture could not be read")
	}
	defer bridge.Release(handler)
	if objects {
		return detectObjects(handler)
	}

	request := bridge.Send(bridge.Send(bridge.Class("VNRecognizeTextRequest"), bridge.Sel("alloc")), bridge.Sel("init"))
	if request == 0 {
		return Result{}, errUnavailable
	}
	defer bridge.Release(request)
	// 0 is the accurate level, 1 the fast one.
	bridge.Send1(request, bridge.Sel("setRecognitionLevel:"), 0)
	// The languages the user is likeliest to photograph, in the order the
	// framework tries them; it reads what it knows and says nothing of the
	// rest.
	if language != "" {
		lang := bridge.NewString(language)
		array := bridge.NewArray(lang)
		bridge.Send1(request, bridge.Sel("setRecognitionLanguages:"), array)
		bridge.Release(array)
		bridge.Release(lang)
	} else {
		if objc.Send[bool](objc.ID(request), objc.RegisterName("respondsToSelector:"), objc.RegisterName("setAutomaticallyDetectsLanguage:")) {
			bridge.Send1(request, bridge.Sel("setAutomaticallyDetectsLanguage:"), 1)
		}
	}
	requestsIDs := []uintptr{request}
	var barcode uintptr
	if codes {
		barcode = bridge.Send(bridge.Class("VNDetectBarcodesRequest"), bridge.Sel("new"))
		if barcode != 0 {
			defer bridge.Release(barcode)
			requestsIDs = append(requestsIDs, barcode)
		}
	}
	var face uintptr
	if faces {
		face = bridge.Send(bridge.Class("VNDetectFaceRectanglesRequest"), bridge.Sel("new"))
		if face == 0 {
			return Result{}, ErrUnavailable
		}
		defer bridge.Release(face)
		requestsIDs = append(requestsIDs, face)
	}
	requests := bridge.NewArray(requestsIDs...)
	defer bridge.Release(requests)
	var errPtr uintptr
	if !bridge.SendBool2(handler, bridge.Sel("performRequests:error:"), requests, uintptr(unsafe.Pointer(&errPtr))) {
		if errPtr != 0 {
			// An NSError, whose description is the string to show.
			return Result{}, fmt.Errorf("ocr: %s", bridge.String(bridge.Send(errPtr, bridge.Sel("localizedDescription"))))
		}
		return Result{}, errors.New("ocr: the picture could not be read")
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
	result := Result{}
	for _, line := range lines {
		result.Regions = append(result.Regions, Region{Text: strings.TrimSpace(line.text), X: float32(line.x),
			Y: float32(1 - line.top()), Width: float32(line.w), Height: float32(line.h)})
	}
	result.Text, result.Table = arrangeLines(lines)
	if barcode != 0 {
		seen := make(map[Code]bool)
		for _, observation := range bridge.Items(bridge.Send(barcode, bridge.Sel("results"))) {
			result.CodeRegions = append(result.CodeRegions, observationRegion(observation))
			kind := strings.TrimPrefix(bridge.String(bridge.Send(observation, bridge.Sel("symbology"))), "VNBarcodeSymbology")
			value := bridge.String(bridge.Send(observation, bridge.Sel("payloadStringValue")))
			code := Code{Kind: kind, Value: value}
			if !seen[code] {
				seen[code] = true
				result.Codes = append(result.Codes, code)
			}
		}
	}
	if face != 0 {
		for _, observation := range bridge.Items(bridge.Send(face, bridge.Sel("results"))) {
			result.Faces = append(result.Faces, observationRegion(observation))
		}
	}
	return result, nil
}

func detectObjects(handler uintptr) (Result, error) {
	object := bridge.Send(bridge.Class("VNGenerateObjectnessBasedSaliencyImageRequest"), bridge.Sel("new"))
	if object == 0 {
		return Result{}, ErrUnavailable
	}
	defer bridge.Release(object)
	request := bridge.NewArray(object)
	defer bridge.Release(request)
	var errPtr uintptr
	if !bridge.SendBool2(handler, bridge.Sel("performRequests:error:"), request, uintptr(unsafe.Pointer(&errPtr))) {
		return Result{}, errors.New("ocr: object detection failed")
	}
	var result Result
	for _, observation := range bridge.Items(bridge.Send(object, bridge.Sel("results"))) {
		for _, region := range bridge.Items(bridge.Send(observation, bridge.Sel("salientObjects"))) {
			result.Objects = append(result.Objects, observationRegion(region))
		}
	}
	return result, nil
}

func observationRegion(observation uintptr) Region {
	bounds := bridge.SendRect(observation, bridge.Sel("boundingBox"))
	return Region{X: float32(bounds.X), Y: float32(1 - bounds.Y - bounds.Height), Width: float32(bounds.Width), Height: float32(bounds.Height)}
}
