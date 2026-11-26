//go:build darwin

package screen

import "snipaste/internal/bridge"

// frontmostPID returns the process of the app in front, as the user sees it.
// The app of a screenshot tool never comes in front: its panels take the
// keyboard without activating it.
func frontmostPID() int {
	if err := bridge.Load("AppKit"); err != nil {
		return 0
	}
	workspace := bridge.Send(bridge.Class("NSWorkspace"), bridge.Sel("sharedWorkspace"))
	if workspace == 0 {
		return 0
	}
	app := bridge.Send(workspace, bridge.Sel("frontmostApplication"))
	if app == 0 {
		return 0
	}
	return bridge.SendInt(app, bridge.Sel("processIdentifier"))
}
