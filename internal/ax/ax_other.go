//go:build !darwin

package ax

// Authorized reports whether the app may read the accessibility tree: the
// platforms this app is built for besides macOS have none.
func authorized() bool { return false }

// request asks for the permission, which no other platform offers.
func request() bool { return false }

// at finds the element at a point of the screen, of which other platforms
// have none.
func at(x, y int) (Element, bool) { return Element{}, false }
