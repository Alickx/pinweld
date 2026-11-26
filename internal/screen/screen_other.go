//go:build !darwin

package screen

import "image"

// Authorized reports whether the app may record the screen.
func Authorized() bool { return false }

// RequestAccess asks the system for screen recording.
func RequestAccess() bool { return false }

// Displays returns the active displays.
func Displays() ([]Display, error) { return nil, ErrUnsupported }

// Capture returns the pixels of a display.
func Capture(Display) (*image.RGBA, error) { return nil, ErrUnsupported }

// CaptureAll captures every display.
func CaptureAll() ([]Shot, error) { return nil, ErrUnsupported }

// windows lists the windows on screen.
func windows() ([]Window, error) { return nil, ErrUnsupported }

// frontmostPID returns the process of the app in front.
func frontmostPID() int { return 0 }
