//go:build !windows

package app

import "errors"

func adminSupported() bool { return false }

func adminAccount() bool { return false }

func isElevated() bool { return false }

func relaunchElevated() error {
	return errors.New("administrator start is only available on Windows")
}

func waitForRelaunchParent() {}

func adminTaskExists() bool { return false }

func createAdminTask() error { return nil }

func deleteAdminTask() error { return nil }
