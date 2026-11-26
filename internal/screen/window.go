package screen

import "image"

// Window is a window on the screen, as the system lists it: another app's
// window, or one of the app's own.
type Window struct {
	// ID is the platform's number of the window.
	ID uint32
	// PID is the process that owns it.
	PID int
	// Owner is the name of that process, as the Finder shows it, and Title
	// the name of the window, which the system gives only when the app may
	// record the screen.
	Owner string
	Title string
	// Bounds is where the window is, in points in screen coordinates.
	Bounds image.Rectangle
	// Layer is the window's level: 0 for the windows of apps, higher for
	// panels that float above them, and the menu bar's and the Dock's.
	Layer int
	// Alpha is how opaque it draws, from 0 to 1.
	Alpha float64
}

// FrontmostPID returns the process of the app in front, 0 where the
// platform does not tell.
func FrontmostPID() int { return frontmostPID() }

// Windows returns the windows on screen, the topmost first, as a screenshot
// tool picks one: the app's own windows are left for the caller to drop.
func Windows() ([]Window, error) {
	return windows()
}
