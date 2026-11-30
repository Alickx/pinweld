//go:build !darwin

package app

import "github.com/egoist/mygo"

func placeCaptureWindow(win *mygo.Window, bounds mygo.Rectangle) {
	win.SetBounds(bounds)
}
