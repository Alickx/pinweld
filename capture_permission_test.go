package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCapturePermissionGuide(t *testing.T) {
	const bundle = "/Applications/Snipaste MyGo.app"
	for _, exe := range []string{bundle + "/Contents/MacOS/Snipaste MyGo", "/tmp/snipaste"} {
		guide := &capturePermissionGuide{bundle: captureAppBundle(exe)}
		tester := ui.NewTester(guide.view, 500, 302)
		settings, ok := tester.AccessByRole(ui.RoleButton, "打开系统设置")
		if !ok || settings.Bounds.Y+settings.Bounds.H >= 302 {
			t.Fatalf("permission settings button is not visible: %+v", settings.Bounds)
		}
		_, relaunch := tester.AccessByRole(ui.RoleButton, "重新打开 App")
		if bundled := exe != "/tmp/snipaste"; relaunch != bundled || tester.HasText(bundle) != bundled {
			t.Fatalf("guide does not match its launch path %q", exe)
		}
	}
}
