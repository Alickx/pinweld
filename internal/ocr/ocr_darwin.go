//go:build darwin

package ocr

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"pinweld/internal/bridge"
)

var (
	loadOnce sync.Once
	loadErr  error

	cgOnce                   sync.Once
	cgReady                  bool
	cfDataCreate             func(allocator uintptr, bytes *byte, length int64) uintptr
	cfRelease                func(cf uintptr)
	cgColorSpaceCreateRGB    func() uintptr
	cgColorSpaceRelease       func(space uintptr)
	cgDataProviderWithCFData  func(data uintptr) uintptr
	cgDataProviderRelease     func(provider uintptr)
	cgImageCreate             func(width, height, bitsPerComponent, bitsPerPixel, bytesPerRow uintptr, space uintptr, bitmapInfo uint32, provider uintptr, decode uintptr, shouldInterpolate bool, intent int32) uintptr
	cgImageRelease            func(img uintptr)
)

func loadVision() error {
	loadOnce.Do(func() {
		if err := bridge.Load("Vision"); err != nil {
			loadErr = fmt.Errorf("ocr: %w", err)
			return
		}
		if bridge.Class("VNRecognizeTextRequest") == 0 || bridge.Class("VNImageRequestHandler") == 0 {
			loadErr = errUnavailable
		}
	})
	return loadErr
}

func loadCoreGraphics() bool {
	cgOnce.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		bind := func(lib uintptr, dst any, name string) bool {
			sym, err := purego.Dlsym(lib, name)
			if err != nil {
				return false
			}
			purego.RegisterFunc(dst, sym)
			return true
		}
		if !bind(cf, &cfDataCreate, "CFDataCreate") ||
			!bind(cf, &cfRelease, "CFRelease") ||
			!bind(cg, &cgColorSpaceCreateRGB, "CGColorSpaceCreateDeviceRGB") ||
			!bind(cg, &cgColorSpaceRelease, "CGColorSpaceRelease") ||
			!bind(cg, &cgDataProviderWithCFData, "CGDataProviderCreateWithCFData") ||
			!bind(cg, &cgDataProviderRelease, "CGDataProviderRelease") ||
			!bind(cg, &cgImageCreate, "CGImageCreate") ||
			!bind(cg, &cgImageRelease, "CGImageRelease") {
			return
		}
		cgReady = true
	})
	return cgReady
}

// cgImageFromGo creates an owned CGImageRef directly from img's RGBA pixels,
// bypassing PNG encoding and decoding entirely.
func cgImageFromGo(img image.Image) uintptr {
	if !loadCoreGraphics() || img == nil || img.Bounds().Empty() {
		return 0
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	var rgba *image.RGBA
	if r, ok := img.(*image.RGBA); ok && r.Rect.Min == (image.Point{}) && r.Stride == w*4 && len(r.Pix) >= h*r.Stride {
		rgba = r
	} else {
		rgba = image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	}
	if len(rgba.Pix) == 0 {
		return 0
	}
	cfData := cfDataCreate(0, &rgba.Pix[0], int64(len(rgba.Pix)))
	runtime.KeepAlive(rgba)
	if cfData == 0 {
		return 0
	}
	defer cfRelease(cfData)

	provider := cgDataProviderWithCFData(cfData)
	if provider == 0 {
		return 0
	}
	defer cgDataProviderRelease(provider)

	space := cgColorSpaceCreateRGB()
	if space == 0 {
		return 0
	}
	defer cgColorSpaceRelease(space)

	// kCGImageAlphaPremultipliedLast (1) | kCGBitmapByteOrderDefault (0) matches Go's image.RGBA.
	const bitmapInfo uint32 = 1
	return cgImageCreate(uintptr(w), uintptr(h), 8, 32, uintptr(rgba.Stride), space, bitmapInfo, provider, 0, false, 0)
}

// recognizeImage feeds img directly to Vision as a CGImage, falling back to
// fast PNG encoding if CoreGraphics symbols are unavailable.
func recognizeImage(img image.Image, language string, options recognitionRequest) (Result, error) {
	if err := loadVision(); err != nil {
		return Result{}, err
	}
	cgImg := cgImageFromGo(img)
	if cgImg == 0 {
		raw, err := encodePNG(img)
		if err != nil {
			return Result{}, err
		}
		return recognizePNG(raw, language, options)
	}
	defer cgImageRelease(cgImg)

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := bridge.Send(bridge.Send(bridge.Class("NSAutoreleasePool"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Send(pool, bridge.Sel("drain"))

	handlerOptions := bridge.Send(bridge.Send(bridge.Class("NSDictionary"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Release(handlerOptions)

	handler := bridge.Send(bridge.Class("VNImageRequestHandler"), bridge.Sel("alloc"))
	handler = bridge.Send2(handler, bridge.Sel("initWithCGImage:options:"), cgImg, handlerOptions)
	if handler == 0 {
		return Result{}, errors.New("ocr: the picture could not be read")
	}
	defer bridge.Release(handler)
	return recognizeWithHandler(handler, language, options)
}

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
	if err := loadVision(); err != nil {
		return Result{}, err
	}

	// Everything Vision makes is autoreleased: one pool for the call.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := bridge.Send(bridge.Send(bridge.Class("NSAutoreleasePool"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Send(pool, bridge.Sel("drain"))

	imgData := bridge.Data(data)
	defer bridge.Release(imgData)
	handlerOptions := bridge.Send(bridge.Send(bridge.Class("NSDictionary"), bridge.Sel("alloc")), bridge.Sel("init"))
	defer bridge.Release(handlerOptions)

	handler := bridge.Send(bridge.Class("VNImageRequestHandler"), bridge.Sel("alloc"))
	handler = bridge.Send2(handler, bridge.Sel("initWithData:options:"), imgData, handlerOptions)
	if handler == 0 {
		return Result{}, errors.New("ocr: the picture could not be read")
	}
	defer bridge.Release(handler)
	return recognizeWithHandler(handler, language, options)
}

func recognizeWithHandler(handler uintptr, language string, options recognitionRequest) (Result, error) {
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
