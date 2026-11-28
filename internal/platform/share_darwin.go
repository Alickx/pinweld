package platform

import (
	"errors"

	"github.com/ebitengine/purego/objc"
	"pinweld/internal/bridge"
)

// ShareSupported reports whether native AirDrop sharing is supported on this platform.
func ShareSupported() bool { return true }

// ShareFile shares a local file path via macOS AirDrop.
func ShareFile(path string) error {
	name := objc.ID(bridge.Key("AppKit", "NSSharingServiceNameSendViaAirDrop"))
	if name == 0 {
		return errors.New("系统没有提供 AirDrop 服务")
	}
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	service := objc.ID(objc.GetClass("NSSharingService")).Send(objc.RegisterName("sharingServiceNamed:"), name)
	value := bridge.NewString(path)
	defer bridge.Release(value)
	url := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), objc.ID(value))
	items := bridge.NewArray(uintptr(url))
	defer bridge.Release(items)
	if service == 0 || !objc.Send[bool](service, objc.RegisterName("canPerformWithItems:"), objc.ID(items)) {
		return errors.New("请检查本机 AirDrop 是否可用")
	}
	service.Send(objc.RegisterName("performWithItems:"), objc.ID(items))
	return nil
}
