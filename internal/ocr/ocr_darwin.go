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
func recognizePNG(data []byte, language string, options recognitionRequest) (Result, error) {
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
	handlerOptions := bridge.Send(bridge.Send(bridge.Class("NSDictionary"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Release(handlerOptions)

	handler := bridge.Send(bridge.Class("VNImageRequestHandler"), bridge.Sel("alloc"))
	handler = bridge.Send2(handler, bridge.Sel("initWithData:options:"), image, handlerOptions)
	if handler == 0 {
		return Result{}, errors.New("ocr: the picture could not be read")
	}
	defer bridge.Release(handler)
	if options.objects {
		return detectObjects(handler)
	}

	var requestsIDs []uintptr
	var request uintptr
	if options.text {
		request = bridge.Send(bridge.Class("VNRecognizeTextRequest"), bridge.Sel("new"))
		if request == 0 {
			return Result{}, errUnavailable
		}
		defer bridge.Release(request)
		// 0 is the accurate level, 1 the fast one.
		bridge.Send1(request, bridge.Sel("setRecognitionLevel:"), 0)
		switch {
		case language != "":
			setVisionLanguages(request, language)
		case options.textRanges != nil:
			// An explicit bilingual model reads labels and addresses in the same
			// observation, even when other lines are entirely in English.
			setVisionLanguages(request, "zh-Hans", "en-US")
		case supportsVisionLanguageDetection(request):
			bridge.Send1(request, bridge.Sel("setAutomaticallyDetectsLanguage:"), 1)
		}
		requestsIDs = append(requestsIDs, request)
	}
	var barcode uintptr
	if options.codes {
		barcode = bridge.Send(bridge.Class("VNDetectBarcodesRequest"), bridge.Sel("new"))
		if barcode != 0 {
			defer bridge.Release(barcode)
			requestsIDs = append(requestsIDs, barcode)
		}
	}
	var face uintptr
	if options.faces {
		face = bridge.Send(bridge.Class("VNDetectFaceRectanglesRequest"), bridge.Sel("new"))
		if face == 0 {
			return Result{}, ErrUnavailable
		}
		defer bridge.Release(face)
		requestsIDs = append(requestsIDs, face)
	}
	if len(requestsIDs) == 0 {
		return Result{}, nil
	}
	if err := performVisionRequests(handler, requestsIDs...); err != nil {
		return Result{}, err
	}

	result := Result{}
	if request != 0 {
		observations := bridge.Items(bridge.Send(request, bridge.Sel("results")))
		if len(observations) == 0 && options.textRanges != nil && language == "" && supportsVisionLanguageDetection(request) {
			setVisionLanguages(request, "en-US")
			bridge.Send1(request, bridge.Sel("setAutomaticallyDetectsLanguage:"), 1)
			if performVisionRequests(handler, request) == nil {
				observations = bridge.Items(bridge.Send(request, bridge.Sel("results")))
			}
		}
		var lines []line
		for _, observation := range observations {
			candidates := bridge.Items(bridge.Send1(observation, bridge.Sel("topCandidates:"), 1))
			if len(candidates) == 0 {
				continue
			}
			candidate := candidates[0]
			text := bridge.String(bridge.Send(candidate, bridge.Sel("string")))
			if text == "" {
				continue
			}
			region := observationRegion(observation)
			if options.textRanges != nil {
				region.Text = text
				for _, match := range options.textRanges(text) {
					if match.valid(text) {
						result.Regions = append(result.Regions, visionTextRegion(candidate, region, match))
					}
				}
				continue
			}
			region.Text = strings.TrimSpace(text)
			result.Regions = append(result.Regions, region)
			lines = append(lines, line{text: text, x: float64(region.X), y: 1 - float64(region.Y+region.Height),
				w: float64(region.Width), h: float64(region.Height)})
		}
		result.Text, result.Table = arrangeLines(lines)
	}
	if barcode != 0 {
		seen := make(map[Code]bool)
		for _, observation := range bridge.Items(bridge.Send(barcode, bridge.Sel("results"))) {
			kind := strings.TrimPrefix(bridge.String(bridge.Send(observation, bridge.Sel("symbology"))), "VNBarcodeSymbology")
			region := observationRegion(observation)
			region.Kind = kind
			result.CodeRegions = append(result.CodeRegions, region)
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

func supportsVisionLanguageDetection(request uintptr) bool {
	return objc.Send[bool](objc.ID(request), objc.RegisterName("respondsToSelector:"), objc.RegisterName("setAutomaticallyDetectsLanguage:"))
}

func setVisionLanguages(request uintptr, languages ...string) {
	tags := make([]uintptr, 0, len(languages))
	for _, language := range languages {
		tags = append(tags, bridge.NewString(language))
	}
	array := bridge.NewArray(tags...)
	bridge.Send1(request, bridge.Sel("setRecognitionLanguages:"), array)
	bridge.Release(array)
	for _, tag := range tags {
		bridge.Release(tag)
	}
}

func performVisionRequests(handler uintptr, ids ...uintptr) error {
	requests := bridge.NewArray(ids...)
	defer bridge.Release(requests)
	var errPtr uintptr
	if bridge.SendBool2(handler, bridge.Sel("performRequests:error:"), requests, uintptr(unsafe.Pointer(&errPtr))) {
		return nil
	}
	if errPtr != 0 {
		return fmt.Errorf("ocr: %s", bridge.String(bridge.Send(errPtr, bridge.Sel("localizedDescription"))))
	}
	return errors.New("ocr: the picture could not be read")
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
	bounds := objc.Send[bridge.Rect](objc.ID(observation), objc.RegisterName("boundingBox"))
	return Region{X: float32(bounds.X), Y: float32(1 - bounds.Y - bounds.Height), Width: float32(bounds.Width), Height: float32(bounds.Height)}
}

func visionTextRegion(candidate uintptr, line Region, match TextRange) Region {
	type nsRange struct{ Location, Length uintptr }
	text := line.Text[match.Start:match.End]
	rangeInUTF16 := nsRange{uintptr(utf16Length(line.Text[:match.Start])), uintptr(utf16Length(text))}
	observation := objc.Send[objc.ID](objc.ID(candidate), objc.RegisterName("boundingBoxForRange:error:"), rangeInUTF16, uintptr(0))
	if observation != 0 {
		region := observationRegion(uintptr(observation))
		otherText := strings.TrimSpace(line.Text[:match.Start]+line.Text[match.End:]) != ""
		spanHasOwnBounds := region.Width < line.Width*0.985 || region.Height < line.Height*0.985
		if region.Width > 0 && region.Height > 0 && (!otherText || spanHasOwnBounds) {
			region.Text = text
			return region
		}
	}
	return estimatedTextRegion(line, match)
}
