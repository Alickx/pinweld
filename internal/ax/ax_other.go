//go:build !darwin

package ax

// supported reports whether the platform provides an accessibility API:
// currently only macOS implements control-level inspection.
func supported() bool { return false }

// Authorized reports whether the app may read the accessibility tree: the
// platforms this app is built for besides macOS have none.
func authorized() bool { return false }

// request asks for the permission, which no other platform offers.
func request() bool { return false }

func pathAt(pid, x, y int, parents bool) []Element { return nil }
