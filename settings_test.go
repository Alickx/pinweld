package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
	"snipaste/internal/history"
)

func TestShortcutPairSwapAndRollback(t *testing.T) {
	for _, next := range [][4]string{{"F3", "F6", "F4", "F7"}, {"F5", "Invalid", "F6", "F7"}, {"F5", "F6", "F8", "F5"}} {
		t.Run(next[0]+"-"+next[1], func(t *testing.T) {
			bound := map[string]int{"F4": 0, "F3": 1, "F6": 2, "F7": 3}
			register := func(key string, action int) error {
				if _, ok := bound[key]; ok || key == "Invalid" {
					return errors.New("invalid or occupied key")
				}
				bound[key] = action
				return nil
			}
			undo, err := switchShortcuts([4]string{"F4", "F3", "F6", "F7"}, next, register, func(key string) { delete(bound, key) })
			if next == [4]string{"F3", "F6", "F4", "F7"} {
				if err != nil || !reflect.DeepEqual(bound, map[string]int{"F3": 0, "F6": 1, "F4": 2, "F7": 3}) {
					t.Fatalf("swap = %v, %v", bound, err)
				}
				if err := undo(); err != nil {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("invalid pair succeeded")
			}
			if !reflect.DeepEqual(bound, map[string]int{"F4": 0, "F3": 1, "F6": 2, "F7": 3}) {
				t.Errorf("rollback left %v", bound)
			}
		})
	}
}

func TestPrefsBackwardCompatibleAndAtomic(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("SNIPASTE_DATA_DIR", dir)
	path := filepath.Join(dir, "prefs.json")
	if err := os.WriteFile(path, []byte(`{"captureShortcut":"F4","pinShortcut":"F3","controlPick":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := loadPrefs()
	if p.CaptureShortcut != "F4" || p.ControlPick || p.HistoryLimit != history.DefaultLimit {
		t.Fatalf("legacy prefs = %+v", p)
	}
	p.HistoryLimit = 0
	p.CustomColors[2] = "#127BEE"
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(); !reflect.DeepEqual(got, p) {
		t.Errorf("saved prefs = %+v, want %+v", got, p)
	}
	if got := loadPrefs().swatches()[2]; got.R != 0x12 || got.G != 0x7B || got.B != 0xEE {
		t.Errorf("custom palette did not load: %+v", got)
	}
	if err := os.WriteFile(path, []byte(`{"captureShortcut":"F9","historyLimit":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(); !reflect.DeepEqual(got, defaultPrefs()) {
		t.Errorf("malformed JSON partially applied: %+v", got)
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 1 {
		t.Errorf("atomic saves left temporary files: %v", files)
	}
}

func TestShortcutDefinitions(t *testing.T) {
	p := defaultPrefs()
	seen := make(map[string]bool)
	for _, spec := range shortcutSpecs {
		if seen[spec.id] || defaultChords[spec.id].name == "" {
			t.Fatalf("invalid shortcut definition: %#v", spec)
		}
		seen[spec.id] = true
	}
	if _, err := p.setShortcuts(nil); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		bindings map[string]string
		page     string
	}{
		{map[string]string{"rect": "not-a-key"}, pageAnnotKeys},
		{map[string]string{"rect": "CommandOrControl + c"}, pageAnnotKeys},
		{map[string]string{"pin-crop": "f3"}, pagePinKeys},
		{map[string]string{"window": "Shift+Right"}, pageCaptureKeys},
		{map[string]string{"pin-crop": "F13"}, pagePinKeys},
		{map[string]string{"show-settings": "CmdOrCtrl+W"}, pageAppKeys},
		{map[string]string{"pin-left": "Shift+F4"}, pagePinKeys},
		{map[string]string{"rect": "F4", "pin-crop": "F4"}, ""},
		{map[string]string{"cancel": "F4", "confirm-text": "F4"}, pageAnnotKeys},
	} {
		if page, err := p.setShortcuts(test.bindings); page != test.page || (err == nil) != (page == "") {
			t.Errorf("%v: got %q, %v; wanted %q", test.bindings, page, err, test.page)
		}
	}
}

func TestShortcutOverridesPersist(t *testing.T) {
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("SNIPASTE_DATA_DIR", t.TempDir())
	p := defaultPrefs()
	if _, err := p.setShortcuts(map[string]string{"capture-ui": "", "rect": "option + b", "copy": "", "show-settings": "F10"}); err != nil {
		t.Fatal(err)
	}
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	got := loadPrefs()
	if !reflect.DeepEqual(got, p) || got.shortcut("capture-ui") != "" || got.shortcut("copy") != "" || got.shortcut("show-settings") != "F10" {
		t.Fatalf("saved shortcut overrides = %+v", got)
	}
	if action := got.shortcutAction(scopeCapture, ui.InputEvent{Mods: ui.Alt, PhysicalKey: ui.KeyB}); action != "rect" {
		t.Errorf("physical key resolved to %q", action)
	}
}

func TestSettingsPagesAndShortcutRecording(t *testing.T) {
	s := newSettings(&app{prefs: defaultPrefs()})
	tester := ui.NewTester(s.view, 760, 600)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if !tester.HasText("拾取") || tester.HasText("保存目录") {
		t.Fatalf("unexpected capture page: %q", tester.Texts())
	}
	click("截图包含鼠标指针")
	click("全局与菜单")
	if s.page != pageAppKeys || tester.HasText("截图包含鼠标指针") {
		t.Fatalf("did not navigate to shortcuts: %q", tester.Texts())
	}
	click("录制截图快捷键")
	tester.Key(ui.Alt|ui.Shift, ui.KeyB)
	if value := s.shortcutDraft["capture-ui"].value; value != "Alt+Shift+B" || s.recording != "" {
		t.Fatalf("shortcut recording = %q, recording = %q", value, s.recording)
	}
	click("保存与导出")
	if !tester.HasText("保存目录") || tester.HasText("系统全局") {
		t.Fatalf("unexpected output page: %q", tester.Texts())
	}
	click("恢复本页默认")
	if !s.draft.IncludeCursor || s.shortcutDraft["capture-ui"].value != "Alt+Shift+B" || s.app.prefs.IncludeCursor {
		t.Fatal("switching pages or restoring output changed the other drafts or active prefs")
	}
	click("全局与菜单")
	click("恢复本页默认")
	if s.shortcutDraft["capture-ui"].value != defaultCaptureShortcut || !s.draft.IncludeCursor {
		t.Fatal("reset did not apply only to current shortcut page")
	}
	tester.SetSize(640, 430)
	click("截图操作")
	if footer, ok := tester.AccessByRole(ui.RoleButton, "保存全部"); !ok || footer.Offscreen || footer.Bounds.Y+footer.Bounds.H > 430 {
		t.Fatalf("the long shortcut page pushed the footer out of view: %+v", footer)
	}
}

func TestRemappedCaptureAndPinKeys(t *testing.T) {
	a := &app{prefs: defaultPrefs()}
	if _, err := a.prefs.setShortcuts(map[string]string{"rect": "F8", "display": "F9", "pin-close": "F10", "confirm-text": "Alt+Enter"}); err != nil {
		t.Fatal(err)
	}
	o := testOverlay(900, 700)
	o.sess.app = a
	o.sel = box{X: 100, Y: 100, W: 300, H: 200}
	tester := ui.NewTester(o.view, 900, 700)
	tester.Key(0, ui.KeyR)
	if o.tool != toolSelect {
		t.Fatal("old tool binding still active")
	}
	tester.Key(0, ui.KeyF8)
	if o.tool != toolRect || (tbItem{action: actTool, tool: toolRect}).tooltip(a.keys()) != "矩形　F8" {
		t.Fatal("remapped key did not select the tool or update its hint")
	}
	tester.Key(0, ui.KeyF9)
	if o.sel != o.viewArea() {
		t.Fatalf("remapped display key returned %v", o.sel)
	}
	o.text = &textEdit{value: "备注", editing: -1, tool: toolText}
	o.mode = modeText
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyEnter)
	if o.text == nil {
		t.Fatal("old confirm text shortcut still active")
	}
	tester.Key(ui.Alt, ui.KeyEnter)
	if o.text != nil || len(o.annots.list) != 1 {
		t.Fatal("new confirm text shortcut did not apply text")
	}
	pinned := &pin{app: a, crop: &pinCrop{}}
	pinned.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape})
	if pinned.crop == nil {
		t.Fatal("old crop cancel shortcut still active")
	}
	pinned.input(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyF10})
	if pinned.crop != nil {
		t.Fatal("remapped crop cancel did not close crop")
	}
}
