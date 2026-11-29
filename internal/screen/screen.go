// Package screen captures the displays of the machine.
//
// A screenshot app needs the pixels of a display, with its geometry, before
// it can show anything: the frozen picture is what the user selects and
// draws on. macOS, Windows, and Linux are implemented; elsewhere Capture
// returns ErrUnsupported.
package screen

import (
	"errors"
	"image"
)

// ErrUnsupported is returned where the platform's screen capture is missing.
var ErrUnsupported = errors.New("screen capture is not supported on this platform")

// ErrDenied is returned when the user has not let the app record the screen.
var ErrDenied = errors.New("screen recording is not allowed for this app")

// ErrScrollPermission is returned when macOS has not let the app post input events.
var ErrScrollPermission = errors.New("自动滚动需要 macOS「辅助功能」权限；也可切换到手动滚动")

// ScrollAt sends a wheel step at a screen point. Positive offsets scroll
// right or down; coordinates and offsets are in screen points.
func ScrollAt(at image.Point, dx, dy int) error {
	return scrollAt(at, dx, dy)
}

// Display is a monitor.
type Display struct {
	// ID is the platform's identifier of the display.
	ID uint32
	// Bounds is the display's area in points, in screen coordinates: the
	// primary display's corner is (0, 0) and y grows downward.
	Bounds image.Rectangle
	// Scale is the device pixels a point is drawn with, 2 on a Retina
	// display.
	Scale float64
	// Primary is the display holding the menu bar.
	Primary bool
}

// Shot is a display and its pixels, as Capture returns them.
type Shot struct {
	Display Display
	// Image is the while display, in its pixels: Bounds times Scale.
	Image *image.RGBA
}

type Options struct {
	IncludeCursor    bool
	ExcludeWindows   []uint32
	HideDesktopIcons bool
}

// Point converts a point of the display, relative to its corner, to its
// pixel.
func (s Shot) Pixel(p image.Point) image.Point {
	return image.Pt(int(float64(p.X)*s.Display.Scale), int(float64(p.Y)*s.Display.Scale))
}

// Region returns the part of the shot inside r, a rectangle in points
// relative to the display's corner, in pixels, clamped to the shot.
func (s Shot) Region(r image.Rectangle) image.Rectangle {
	px := s.Pixel(r.Min)
	max := s.Pixel(r.Max)
	return image.Rectangle{Min: px, Max: max}.Intersect(s.Image.Bounds())
}

// At returns the color of the shot at p, a point relative to the display's
// corner, as RGBA bytes.
func (s Shot) At(p image.Point) (r, g, b, a uint8) {
	q := s.Pixel(p)
	if !q.In(s.Image.Bounds()) {
		return 0, 0, 0, 0
	}
	i := s.Image.PixOffset(q.X, q.Y)
	pix := s.Image.Pix[i : i+4 : i+4]
	return pix[0], pix[1], pix[2], pix[3]
}
