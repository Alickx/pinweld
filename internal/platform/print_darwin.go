package platform

import (
	"errors"

	"github.com/ebitengine/purego/objc"
	"pinweld/internal/bridge"
)

// PrintSupported reports whether native PDF printing is supported on this platform.
func PrintSupported() bool { return true }

// PrintPDF opens the macOS print panel for a PDF document.
func PrintPDF(data []byte) error {
	if err := bridge.Load("PDFKit"); err != nil {
		return err
	}
	pool := bridge.Send(bridge.Class("NSAutoreleasePool"), bridge.Sel("new"))
	defer bridge.Send(pool, bridge.Sel("drain"))
	bytes := bridge.Data(data)
	defer bridge.Release(bytes)
	document := bridge.Send1(bridge.Send(bridge.Class("PDFDocument"), bridge.Sel("alloc")), bridge.Sel("initWithData:"), bytes)
	if document == 0 {
		return errors.New("打印预览无法读取图片")
	}
	defer bridge.Release(document)
	// PDFKit can create an operation with nil print info that crashes when run.
	printInfo := objc.ID(bridge.Class("NSPrintInfo")).Send(objc.RegisterName("sharedPrintInfo"))
	const scaleToFit = 1
	operation := objc.ID(document).Send(objc.RegisterName("printOperationForPrintInfo:scalingMode:autoRotate:"), printInfo, scaleToFit, true)
	if operation == 0 {
		return errors.New("无法创建打印任务")
	}
	operation.Send(objc.RegisterName("setShowsPrintPanel:"), true)
	operation.Send(objc.RegisterName("runOperation"))
	return nil
}
