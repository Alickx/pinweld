package app

import (
	"github.com/egoist/mygo"
	"pinweld/internal/bridge"
)

func placeCaptureWindow(win *mygo.Window, bounds mygo.Rectangle) {
	const (
		nonactivatingPanel = 1 << 7 // NSWindowStyleMaskNonactivatingPanel; borderless adds no bits.
		popUpMenuLevel     = 101    // NSPopUpMenuWindowLevel
	)
	native := win.NativeHandle()
	// MyGo's frameless panels are still titled. A borderless panel can use
	// the full screen frame without AppKit keeping its title bar in the work area.
	bridge.Send1(native, bridge.Sel("setStyleMask:"), nonactivatingPanel)
	// MyGo's floating level is below both the menu bar and the Dock.
	bridge.Send1(native, bridge.Sel("setLevel:"), popUpMenuLevel)
	win.SetBounds(bounds)
}
