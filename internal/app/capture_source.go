//go:build !e2e

package app

import "pinweld/internal/screen"

func captureScreens(options screen.Options) ([]screen.Shot, error) { return screen.CaptureAll(options) }

func scrollFrameSource(display screen.Display, region box, windows []screen.Window) (scrollSource, scrollStep) {
	return liveScrollSource(display, region), liveScrollStep(region, windows)
}

func configureUpdateController(*updateController) {}
