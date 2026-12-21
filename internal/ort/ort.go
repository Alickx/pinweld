// Package ort is a minimal, CGO-free ONNX Runtime C API wrapper using purego.
// It supports ONNX Runtime 1.17+ on macOS (arm64/amd64), Windows (amd64/arm64),
// and Linux without requiring cgo or bundling runtime binaries in the app.
package ort

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	// Request C API version 17 (ORT 1.17+): every function we use is in the
	// stable prefix of OrtApi since ORT 1.17 and remains binary-compatible
	// across ORT 1.17 ~ 1.28+.
	ortAPIVersion uint32 = 17

	ortLoggingLevelError int32 = 3
	ortArenaAllocator    int32 = 0
	ortMemTypeDefault    int32 = 0

	ortTensorFloat32 int32 = 1
)

type ortApiBase struct {
	GetAPI           uintptr
	GetVersionString uintptr
}

// ortApi mirrors the leading stable function pointer table of OrtApi in
// onnxruntime_c_api.h (indices 0..126 are frozen across ORT 1.17 ~ 1.28+).
type ortApi struct {
	CreateStatus                               uintptr // 0
	GetErrorCode                               uintptr // 1
	GetErrorMessage                            uintptr // 2
	CreateEnv                                  uintptr // 3
	CreateEnvWithCustomLogger                  uintptr // 4
	EnableTelemetryEvents                      uintptr // 5
	DisableTelemetryEvents                     uintptr // 6
	CreateSession                              uintptr // 7
	CreateSessionFromArray                     uintptr // 8
	Run                                        uintptr // 9
	CreateSessionOptions                       uintptr // 10
	SetOptimizedModelFilePath                  uintptr // 11
	CloneSessionOptions                        uintptr // 12
	SetSessionExecutionMode                    uintptr // 13
	EnableProfiling                            uintptr // 14
	DisableProfiling                           uintptr // 15
	EnableMemPattern                           uintptr // 16
	DisableMemPattern                          uintptr // 17
	EnableCpuMemArena                          uintptr // 18
	DisableCpuMemArena                         uintptr // 19
	SetSessionLogId                            uintptr // 20
	SetSessionLogVerbosityLevel                uintptr // 21
	SetSessionLogSeverityLevel                 uintptr // 22
	SetSessionGraphOptimizationLevel           uintptr // 23
	SetIntraOpNumThreads                       uintptr // 24
	SetInterOpNumThreads                       uintptr // 25
	CreateCustomOpDomain                       uintptr // 26
	CustomOpDomain_Add                         uintptr // 27
	AddCustomOpDomain                          uintptr // 28
	RegisterCustomOpsLibrary                   uintptr // 29
	SessionGetInputCount                       uintptr // 30
	SessionGetOutputCount                      uintptr // 31
	SessionGetOverridableInitializerCount      uintptr // 32
	SessionGetInputTypeInfo                    uintptr // 33
	SessionGetOutputTypeInfo                   uintptr // 34
	SessionGetOverridableInitializerTypeInfo   uintptr // 35
	SessionGetInputName                        uintptr // 36
	SessionGetOutputName                       uintptr // 37
	SessionGetOverridableInitializerName       uintptr // 38
	CreateRunOptions                           uintptr // 39
	RunOptionsSetRunLogVerbosityLevel          uintptr // 40
	RunOptionsSetRunLogSeverityLevel           uintptr // 41
	RunOptionsSetRunTag                        uintptr // 42
	RunOptionsGetRunLogVerbosityLevel          uintptr // 43
	RunOptionsGetRunLogSeverityLevel           uintptr // 44
	RunOptionsGetRunTag                        uintptr // 45
	RunOptionsSetTerminate                     uintptr // 46
	RunOptionsUnsetTerminate                   uintptr // 47
	CreateTensorAsOrtValue                     uintptr // 48
	CreateTensorWithDataAsOrtValue             uintptr // 49
	IsTensor                                   uintptr // 50
	GetTensorMutableData                       uintptr // 51
	FillStringTensor                           uintptr // 52
	GetStringTensorDataLength                  uintptr // 53
	GetStringTensorContent                     uintptr // 54
	CastTypeInfoToTensorInfo                   uintptr // 55
	GetOnnxTypeFromTypeInfo                    uintptr // 56
	CreateTensorTypeAndShapeInfo               uintptr // 57
	SetTensorElementType                       uintptr // 58
	SetDimensions                              uintptr // 59
	GetTensorElementType                       uintptr // 60
	GetDimensionsCount                         uintptr // 61
	GetDimensions                              uintptr // 62
	GetSymbolicDimensions                      uintptr // 63
	GetTensorShapeElementCount                 uintptr // 64
	GetTensorTypeAndShape                      uintptr // 65
	GetTypeInfo                                uintptr // 66
	GetValueType                               uintptr // 67
	CreateMemoryInfo                           uintptr // 68
	CreateCpuMemoryInfo                        uintptr // 69
	CompareMemoryInfo                          uintptr // 70
	MemoryInfoGetName                          uintptr // 71
	MemoryInfoGetId                            uintptr // 72
	MemoryInfoGetMemType                       uintptr // 73
	MemoryInfoGetType                          uintptr // 74
	AllocatorAlloc                             uintptr // 75
	AllocatorFree                              uintptr // 76
	AllocatorGetInfo                           uintptr // 77
	GetAllocatorWithDefaultOptions             uintptr // 78
	AddFreeDimensionOverride                   uintptr // 79
	GetValue                                   uintptr // 80
	GetValueCount                              uintptr // 81
	CreateValue                                uintptr // 82
	CreateOpaqueValue                          uintptr // 83
	GetOpaqueValue                             uintptr // 84
	KernelInfoGetAttribute_float               uintptr // 85
	KernelInfoGetAttribute_int64               uintptr // 86
	KernelInfoGetAttribute_string              uintptr // 87
	KernelContext_GetInputCount                uintptr // 88
	KernelContext_GetOutputCount               uintptr // 89
	KernelContext_GetInput                     uintptr // 90
	KernelContext_GetOutput                    uintptr // 91
	ReleaseEnv                                 uintptr // 92
	ReleaseStatus                              uintptr // 93
	ReleaseMemoryInfo                          uintptr // 94
	ReleaseSession                             uintptr // 95
	ReleaseValue                               uintptr // 96
	ReleaseRunOptions                          uintptr // 97
	ReleaseTypeInfo                            uintptr // 98
	ReleaseTensorTypeAndShapeInfo              uintptr // 99
	ReleaseSessionOptions                      uintptr // 100
	ReleaseCustomOpDomain                      uintptr // 101
	GetDenotationFromTypeInfo                  uintptr // 102
	CastTypeInfoToMapTypeInfo                  uintptr // 103
	CastTypeInfoToSequenceTypeInfo             uintptr // 104
	GetMapKeyType                              uintptr // 105
	GetMapValueType                            uintptr // 106
	GetSequenceElementType                     uintptr // 107
	ReleaseMapTypeInfo                         uintptr // 108
	ReleaseSequenceTypeInfo                    uintptr // 109
	SessionEndProfiling                        uintptr // 110
	SessionGetModelMetadata                    uintptr // 111
	ModelMetadataGetProducerName               uintptr // 112
	ModelMetadataGetGraphName                  uintptr // 113
	ModelMetadataGetDomain                     uintptr // 114
	ModelMetadataGetDescription                uintptr // 115
	ModelMetadataLookupCustomMetadataMap       uintptr // 116
	ModelMetadataGetVersion                    uintptr // 117
	ReleaseModelMetadata                       uintptr // 118
	CreateEnvWithGlobalThreadPools             uintptr // 119
	DisablePerSessionThreads                   uintptr // 120
	CreateThreadingOptions                     uintptr // 121
	ReleaseThreadingOptions                    uintptr // 122
	ModelMetadataGetCustomMetadataMapKeys      uintptr // 123
	AddFreeDimensionOverrideByName             uintptr // 124
	GetAvailableProviders                      uintptr // 125
	ReleaseAvailableProviders                  uintptr // 126
}

type apiFuncs struct {
	getVersionString                     func() *byte
	getErrorMessage                      func(status uintptr) *byte
	releaseStatus                        func(status uintptr)
	createEnv                            func(logLevel int32, logID *byte, out *uintptr) uintptr
	releaseEnv                           func(env uintptr)
	createSessionOptions                 func(out *uintptr) uintptr
	disableCpuMemArena                   func(opts uintptr) uintptr
	setIntraOpNumThreads                 func(opts uintptr, threads int32) uintptr
	setGraphOptLevel                     func(opts uintptr, level int32) uintptr
	releaseSessionOptions                func(opts uintptr)
	createSession                        func(env uintptr, modelPath unsafe.Pointer, opts uintptr, out *uintptr) uintptr
	releaseSession                       func(sess uintptr)
	sessionGetInputCount                 func(sess uintptr, out *uintptr) uintptr
	sessionGetOutputCount                func(sess uintptr, out *uintptr) uintptr
	sessionGetInputName                  func(sess uintptr, index uintptr, alloc uintptr, out **byte) uintptr
	sessionGetOutputName                 func(sess uintptr, index uintptr, alloc uintptr, out **byte) uintptr
	sessionGetModelMetadata              func(sess uintptr, out *uintptr) uintptr
	modelMetadataLookupCustomMetadataMap func(meta uintptr, alloc uintptr, key *byte, out **byte) uintptr
	releaseModelMetadata                 func(meta uintptr)
	getAllocatorWithDefaultOptions       func(out *uintptr) uintptr
	allocatorFree                        func(alloc uintptr, ptr unsafe.Pointer) uintptr
	createCpuMemoryInfo                  func(allocType int32, memType int32, out *uintptr) uintptr
	releaseMemoryInfo                    func(info uintptr)
	createTensorWithData                 func(memInfo uintptr, data unsafe.Pointer, dataLen uintptr, shape *int64, shapeLen uintptr, elemType int32, out *uintptr) uintptr
	getTensorMutableData                 func(val uintptr, out *unsafe.Pointer) uintptr
	getTensorTypeAndShape                func(val uintptr, out *uintptr) uintptr
	getDimensionsCount                   func(info uintptr, out *uintptr) uintptr
	getDimensions                        func(info uintptr, dims *int64, count uintptr) uintptr
	releaseTensorTypeAndShapeInfo        func(info uintptr)
	releaseValue                         func(val uintptr)
	run                                  func(sess uintptr, runOpts uintptr, inputNames **byte, inputs *uintptr, inputLen uintptr, outputNames **byte, outputLen uintptr, outputs *uintptr) uintptr
}

// Engine holds a loaded ONNX Runtime dynamic library and shared OrtEnv.
type Engine struct {
	mu      sync.Mutex
	handle  uintptr
	env     uintptr
	memInfo uintptr
	alloc   uintptr
	fn      apiFuncs
	version string
}

// NewEngine loads onnxruntime from libPath and initializes a shared OrtEnv.
func NewEngine(libPath string) (*Engine, error) {
	handle, err := loadLibrary(libPath)
	if err != nil {
		return nil, err
	}
	sym, err := findSymbol(handle, "OrtGetApiBase")
	if err != nil {
		closeLibrary(handle)
		return nil, fmt.Errorf("ort: OrtGetApiBase symbol missing: %w", err)
	}
	var getBase func() *ortApiBase
	purego.RegisterFunc(&getBase, sym)
	base := getBase()
	if base == nil {
		closeLibrary(handle)
		return nil, errors.New("ort: OrtGetApiBase returned nil")
	}

	e := &Engine{handle: handle}
	purego.RegisterFunc(&e.fn.getVersionString, base.GetVersionString)
	if vPtr := e.fn.getVersionString(); vPtr != nil {
		e.version = goStringFromC(vPtr)
	}

	var getAPI func(uint32) *ortApi
	purego.RegisterFunc(&getAPI, base.GetAPI)
	api := getAPI(ortAPIVersion)
	if api == nil {
		e.Close()
		return nil, fmt.Errorf("ort: runtime %s does not support C API v%d", e.version, ortAPIVersion)
	}

	purego.RegisterFunc(&e.fn.getErrorMessage, api.GetErrorMessage)
	purego.RegisterFunc(&e.fn.releaseStatus, api.ReleaseStatus)
	purego.RegisterFunc(&e.fn.createEnv, api.CreateEnv)
	purego.RegisterFunc(&e.fn.releaseEnv, api.ReleaseEnv)
	purego.RegisterFunc(&e.fn.createSessionOptions, api.CreateSessionOptions)
	if api.DisableCpuMemArena != 0 {
		purego.RegisterFunc(&e.fn.disableCpuMemArena, api.DisableCpuMemArena)
	}
	purego.RegisterFunc(&e.fn.setIntraOpNumThreads, api.SetIntraOpNumThreads)
	purego.RegisterFunc(&e.fn.setGraphOptLevel, api.SetSessionGraphOptimizationLevel)
	purego.RegisterFunc(&e.fn.releaseSessionOptions, api.ReleaseSessionOptions)
	purego.RegisterFunc(&e.fn.createSession, api.CreateSession)
	purego.RegisterFunc(&e.fn.releaseSession, api.ReleaseSession)
	purego.RegisterFunc(&e.fn.sessionGetInputCount, api.SessionGetInputCount)
	purego.RegisterFunc(&e.fn.sessionGetOutputCount, api.SessionGetOutputCount)
	purego.RegisterFunc(&e.fn.sessionGetInputName, api.SessionGetInputName)
	purego.RegisterFunc(&e.fn.sessionGetOutputName, api.SessionGetOutputName)
	purego.RegisterFunc(&e.fn.sessionGetModelMetadata, api.SessionGetModelMetadata)
	purego.RegisterFunc(&e.fn.modelMetadataLookupCustomMetadataMap, api.ModelMetadataLookupCustomMetadataMap)
	purego.RegisterFunc(&e.fn.releaseModelMetadata, api.ReleaseModelMetadata)
	purego.RegisterFunc(&e.fn.getAllocatorWithDefaultOptions, api.GetAllocatorWithDefaultOptions)
	purego.RegisterFunc(&e.fn.allocatorFree, api.AllocatorFree)
	purego.RegisterFunc(&e.fn.createCpuMemoryInfo, api.CreateCpuMemoryInfo)
	purego.RegisterFunc(&e.fn.releaseMemoryInfo, api.ReleaseMemoryInfo)
	purego.RegisterFunc(&e.fn.createTensorWithData, api.CreateTensorWithDataAsOrtValue)
	purego.RegisterFunc(&e.fn.getTensorMutableData, api.GetTensorMutableData)
	purego.RegisterFunc(&e.fn.getTensorTypeAndShape, api.GetTensorTypeAndShape)
	purego.RegisterFunc(&e.fn.getDimensionsCount, api.GetDimensionsCount)
	purego.RegisterFunc(&e.fn.getDimensions, api.GetDimensions)
	purego.RegisterFunc(&e.fn.releaseTensorTypeAndShapeInfo, api.ReleaseTensorTypeAndShapeInfo)
	purego.RegisterFunc(&e.fn.releaseValue, api.ReleaseValue)
	purego.RegisterFunc(&e.fn.run, api.Run)

	logID := append([]byte("pinweld"), 0)
	if err := e.check(e.fn.createEnv(ortLoggingLevelError, &logID[0], &e.env)); err != nil {
		e.Close()
		return nil, fmt.Errorf("ort: CreateEnv: %w", err)
	}
	if err := e.check(e.fn.getAllocatorWithDefaultOptions(&e.alloc)); err != nil {
		e.Close()
		return nil, fmt.Errorf("ort: GetAllocator: %w", err)
	}
	if err := e.check(e.fn.createCpuMemoryInfo(ortArenaAllocator, ortMemTypeDefault, &e.memInfo)); err != nil {
		e.Close()
		return nil, fmt.Errorf("ort: CreateCpuMemoryInfo: %w", err)
	}
	return e, nil
}

func (e *Engine) Version() string { return e.version }

func (e *Engine) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.memInfo != 0 {
		e.fn.releaseMemoryInfo(e.memInfo)
		e.memInfo = 0
	}
	if e.env != 0 {
		e.fn.releaseEnv(e.env)
		e.env = 0
	}
	if e.handle != 0 {
		closeLibrary(e.handle)
		e.handle = 0
	}
}

func (e *Engine) check(status uintptr) error {
	if status == 0 {
		return nil
	}
	msg := goStringFromC(e.fn.getErrorMessage(status))
	e.fn.releaseStatus(status)
	return errors.New(msg)
}

// Session is an instantiated ONNX model ready for inference.
type Session struct {
	engine      *Engine
	handle      uintptr
	InputNames  []string
	OutputNames []string
	inputC      [][]byte
	outputC     [][]byte
	mu          sync.Mutex
}

// NewSession loads an ONNX model file using CPU threads tuned for desktop OCR.
func (e *Engine) NewSession(modelPath string, threads int) (*Session, error) {
	if threads <= 0 {
		threads = min(4, max(1, runtime.NumCPU()/2))
	}
	var opts uintptr
	if err := e.check(e.fn.createSessionOptions(&opts)); err != nil {
		return nil, err
	}
	defer e.fn.releaseSessionOptions(opts)
	_ = e.check(e.fn.setIntraOpNumThreads(opts, int32(threads)))
	_ = e.check(e.fn.setGraphOptLevel(opts, 99)) // ORT_ENABLE_ALL
	if e.fn.disableCpuMemArena != nil {
		// Prevent ORT's CPU arena from holding peak inference slabs indefinitely
		// between screenshot OCR calls.
		_ = e.check(e.fn.disableCpuMemArena(opts))
	}

	pathPtr, keepAlive, err := stringToPathPtr(modelPath)
	if err != nil {
		return nil, err
	}
	var sessHandle uintptr
	err = e.check(e.fn.createSession(e.env, pathPtr, opts, &sessHandle))
	runtime.KeepAlive(keepAlive)
	if err != nil {
		return nil, fmt.Errorf("ort: CreateSession(%s): %w", modelPath, err)
	}

	s := &Session{engine: e, handle: sessHandle}
	if err := s.queryIO(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Session) queryIO() error {
	e := s.engine
	var inCount, outCount uintptr
	if err := e.check(e.fn.sessionGetInputCount(s.handle, &inCount)); err != nil {
		return err
	}
	if err := e.check(e.fn.sessionGetOutputCount(s.handle, &outCount)); err != nil {
		return err
	}
	for i := uintptr(0); i < inCount; i++ {
		var namePtr *byte
		if err := e.check(e.fn.sessionGetInputName(s.handle, i, e.alloc, &namePtr)); err != nil {
			return err
		}
		name := goStringFromC(namePtr)
		_ = e.check(e.fn.allocatorFree(e.alloc, unsafe.Pointer(namePtr)))
		s.InputNames = append(s.InputNames, name)
		s.inputC = append(s.inputC, append([]byte(name), 0))
	}
	for i := uintptr(0); i < outCount; i++ {
		var namePtr *byte
		if err := e.check(e.fn.sessionGetOutputName(s.handle, i, e.alloc, &namePtr)); err != nil {
			return err
		}
		name := goStringFromC(namePtr)
		_ = e.check(e.fn.allocatorFree(e.alloc, unsafe.Pointer(namePtr)))
		s.OutputNames = append(s.OutputNames, name)
		s.outputC = append(s.outputC, append([]byte(name), 0))
	}
	return nil
}

// CustomMetadata looks up a custom metadata entry embedded in the ONNX model
// (e.g., RapidOCR / RapidTable store their character dictionaries under key
// "character").
func (s *Session) CustomMetadata(key string) (string, bool) {
	e := s.engine
	var meta uintptr
	if err := e.check(e.fn.sessionGetModelMetadata(s.handle, &meta)); err != nil || meta == 0 {
		return "", false
	}
	defer e.fn.releaseModelMetadata(meta)
	keyC := append([]byte(key), 0)
	var valPtr *byte
	err := e.check(e.fn.modelMetadataLookupCustomMetadataMap(meta, e.alloc, &keyC[0], &valPtr))
	runtime.KeepAlive(keyC)
	if err != nil || valPtr == nil {
		return "", false
	}
	val := goStringFromC(valPtr)
	_ = e.check(e.fn.allocatorFree(e.alloc, unsafe.Pointer(valPtr)))
	return val, true
}

func (s *Session) Close() {
	if s == nil || s.handle == 0 {
		return
	}
	s.engine.fn.releaseSession(s.handle)
	s.handle = 0
}

// TensorFloat32 is a materialized output tensor copied safely into Go memory.
type TensorFloat32 struct {
	Name  string
	Shape []int64
	Data  []float32
}

// RunFloat32 executes the session with a single float32 input tensor and returns
// all float32 output tensors copied safely into Go slices.
func (s *Session) RunFloat32(inputName string, shape []int64, data []float32) ([]TensorFloat32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(data) == 0 || len(shape) == 0 {
		return nil, errors.New("ort: empty input tensor")
	}
	e := s.engine
	inIdx := 0
	if inputName != "" {
		found := false
		for i, n := range s.InputNames {
			if n == inputName {
				inIdx = i
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("ort: unknown input %q", inputName)
		}
	}

	var inVal uintptr
	err := e.check(e.fn.createTensorWithData(
		e.memInfo,
		unsafe.Pointer(&data[0]),
		uintptr(len(data)*4),
		&shape[0],
		uintptr(len(shape)),
		ortTensorFloat32,
		&inVal,
	))
	if err != nil {
		return nil, fmt.Errorf("ort: create input tensor: %w", err)
	}
	defer e.fn.releaseValue(inVal)

	inNamePtrs := []*byte{&s.inputC[inIdx][0]}
	inVals := []uintptr{inVal}
	outCount := len(s.OutputNames)
	outNamePtrs := make([]*byte, outCount)
	for i := range s.outputC {
		outNamePtrs[i] = &s.outputC[i][0]
	}
	outVals := make([]uintptr, outCount)

	err = e.check(e.fn.run(
		s.handle,
		0,
		&inNamePtrs[0],
		&inVals[0],
		1,
		&outNamePtrs[0],
		uintptr(outCount),
		&outVals[0],
	))
	runtime.KeepAlive(data)
	runtime.KeepAlive(shape)
	runtime.KeepAlive(inNamePtrs)
	runtime.KeepAlive(outNamePtrs)
	if err != nil {
		return nil, fmt.Errorf("ort: Run: %w", err)
	}
	defer func() {
		for _, v := range outVals {
			if v != 0 {
				e.fn.releaseValue(v)
			}
		}
	}()

	results := make([]TensorFloat32, 0, outCount)
	for i, v := range outVals {
		if v == 0 {
			continue
		}
		var info uintptr
		if err := e.check(e.fn.getTensorTypeAndShape(v, &info)); err != nil {
			return nil, err
		}
		var dimCount uintptr
		err := e.check(e.fn.getDimensionsCount(info, &dimCount))
		var dims []int64
		if err == nil && dimCount > 0 {
			dims = make([]int64, dimCount)
			err = e.check(e.fn.getDimensions(info, &dims[0], dimCount))
		}
		e.fn.releaseTensorTypeAndShapeInfo(info)
		if err != nil {
			return nil, err
		}
		total := int64(1)
		for _, d := range dims {
			if d < 0 {
				return nil, fmt.Errorf("ort: negative output dim %v", dims)
			}
			total *= d
		}
		var rawPtr unsafe.Pointer
		if err := e.check(e.fn.getTensorMutableData(v, &rawPtr)); err != nil {
			return nil, err
		}
		copied := make([]float32, total)
		if total > 0 && rawPtr != nil {
			src := unsafe.Slice((*float32)(rawPtr), total)
			copy(copied, src)
		}
		results = append(results, TensorFloat32{
			Name:  s.OutputNames[i],
			Shape: dims,
			Data:  copied,
		})
	}
	return results, nil
}

func goStringFromC(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for n < 16<<20 {
		if *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) == 0 {
			break
		}
		n++
	}
	return string(unsafe.Slice(p, n))
}
