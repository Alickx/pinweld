//go:build !darwin && !windows && (!linux || android)

package screen

import "image"

// HideDesktopIconsSupported reports whether hiding desktop icons during capture
// is supported on this platform.
func HideDesktopIconsSupported() bool { return false }

// Authorized reports whether the app may record the screen.
func Authorized() bool { return false }

// Displays returns the active displays.
func Displays() ([]Display, error) { return nil, ErrUnsupported }

// Capture returns the pixels of a display.
func Capture(Display) (*image.RGBA, error) { return nil, ErrUnsupported }

// CaptureAll captures every display.
func CaptureAll(Options) ([]Shot, error) { return nil, ErrUnsupported }

func CaptureDisplay(uint32, Options) (Shot, error) { return Shot{}, ErrUnsupported }

func CaptureDisplayRegion(uint32, image.Rectangle, Options) (Shot, error) {
	return Shot{}, ErrUnsupported
}

func CaptureWindow(Window, bool) (*image.RGBA, float64, error) { return nil, 0, ErrUnsupported }

func WindowID(uintptr) uint32 { return 0 }

func WarpCursor(x, y float64) bool { return false }

// windows lists the windows on screen.
func windows() ([]Window, error) { return nil, ErrUnsupported }

// frontmostPID returns the process of the app in front.
func frontmostPID() int { return 0 }
