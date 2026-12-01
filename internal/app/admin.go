package app

import (
	"log"
	"strconv"

	"github.com/egoist/mygo"
)

const (
	adminWaitFlag = "--wait-for-pid"
	adminTaskName = "Pinweld (Run As Admin)"
)

// adminWaitPIDArg returns the process an elevated copy waits for: the last
// --wait-for-pid value of a relaunch.
func adminWaitPIDArg(args []string) int {
	pid := 0
	for i, arg := range args {
		if arg == adminWaitFlag && i+1 < len(args) {
			if n, err := strconv.Atoi(args[i+1]); err == nil && n > 0 {
				pid = n
			}
		}
	}
	return pid
}

func adminTaskQueryArgs() []string {
	return []string{"/Query", "/TN", adminTaskName}
}

func adminTaskCreateArgs(exe string) []string {
	return []string{"/Create", "/F", "/SC", "ONLOGON", "/RL", "HIGHEST", "/IT",
		"/TN", adminTaskName, "/TR", `'` + exe + `'`}
}

func adminTaskDeleteArgs() []string {
	return []string{"/Delete", "/F", "/TN", adminTaskName}
}

// loginItemEnabled reports whether the app starts at login. While the app
// starts as administrator that is a Task Scheduler task; otherwise it is
// the per-user Run key of mygo.App.
func (a *app) loginItemEnabled() bool {
	if a.prefs.RunAsAdmin && adminTaskExists() {
		return true
	}
	return mygo.App.OpenAtLogin()
}

// setLoginItem turns starting at login on or off, moving the entry between
// the Run key and the administrator task when admin changes.
func (a *app) setLoginItem(open, admin bool) error {
	if !adminSupported() {
		return mygo.App.SetOpenAtLogin(open)
	}
	if admin && !isElevated() {
		// The elevated copy migrates the Run entry to the task. Drop a
		// task left from an earlier administrator session first, so the
		// two entries never launch together.
		if adminTaskExists() {
			if err := deleteAdminTask(); err != nil {
				return err
			}
		}
		return mygo.App.SetOpenAtLogin(open)
	}
	if admin {
		if open {
			if err := createAdminTask(); err != nil {
				return err
			}
		} else {
			_ = deleteAdminTask()
		}
		return mygo.App.SetOpenAtLogin(false)
	}
	if adminTaskExists() {
		if err := deleteAdminTask(); err != nil {
			return err
		}
	}
	return mygo.App.SetOpenAtLogin(open)
}

// applyAdminStart requests administrator rights at startup when the
// setting asks for them. It reports whether an elevated copy was started,
// in which case this process is quitting.
func (a *app) applyAdminStart() bool {
	if !adminSupported() {
		return false
	}
	if !a.prefs.RunAsAdmin {
		_ = deleteAdminTask()
		return false
	}
	if !isElevated() {
		started, err := a.restartElevated()
		if err != nil {
			log.Printf("admin start: %v", err)
		}
		return started
	}
	a.adminManageLoginItem()
	return false
}

// applyAdminModeChange applies a saved administrator setting without
// waiting for the next launch: turning it on starts an elevated copy;
// turning it off leaves this process as it is and only affects the next
// launch.
func (a *app) applyAdminModeChange(old, next prefs) bool {
	if !adminSupported() || old.RunAsAdmin == next.RunAsAdmin {
		return false
	}
	if !next.RunAsAdmin {
		return false
	}
	if !isElevated() {
		started, err := a.restartElevated()
		if err != nil {
			log.Printf("admin start: %v", err)
		}
		return started
	}
	a.adminManageLoginItem()
	return false
}

// adminManageLoginItem keeps the administrator task and the Run key in
// step while the app is elevated.
func (a *app) adminManageLoginItem() {
	if !adminSupported() || !isElevated() {
		return
	}
	if a.loginItemEnabled() {
		if err := createAdminTask(); err != nil {
			log.Printf("admin login: %v", err)
			return
		}
	} else {
		_ = deleteAdminTask()
	}
	if err := mygo.App.SetOpenAtLogin(false); err != nil {
		log.Printf("admin login: %v", err)
	}
}

// restartElevated starts an elevated copy that waits for this process to
// exit, then quits this one.
func (a *app) restartElevated() (bool, error) {
	if err := relaunchElevated(); err != nil {
		return false, err
	}
	mygo.App.Quit()
	return true, nil
}
