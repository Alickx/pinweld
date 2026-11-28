package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCapturePermissionGuide(t *testing.T) {
	bundle := filepath.Join(string(filepath.Separator), "Applications", "Pinweld.app")
	for _, exe := range []string{filepath.Join(bundle, "Contents", "MacOS", "Pinweld"), filepath.Join(string(filepath.Separator), "tmp", "pinweld")} {
		guide := &capturePermissionGuide{bundle: captureAppBundle(exe)}
		tester := ui.NewTester(guide.view, 500, 302)
		settings, ok := tester.AccessByRole(ui.RoleButton, "打开系统设置")
		if !ok || settings.Bounds.Y+settings.Bounds.H >= 302 {
			t.Fatalf("permission settings button is not visible: %+v", settings.Bounds)
		}
		_, relaunch := tester.AccessByRole(ui.RoleButton, "重新打开应用")
		if bundled := exe == filepath.Join(bundle, "Contents", "MacOS", "Pinweld"); relaunch != bundled || tester.HasText(bundle) != bundled {
			t.Fatalf("guide does not match its launch path %q", exe)
		}
	}
}
