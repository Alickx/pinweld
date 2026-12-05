package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/ax"
	"pinweld/internal/content"
	"pinweld/internal/history"
	"pinweld/internal/ocr"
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
	t.Setenv("PINWELD_DATA_DIR", dir)
	path := filepath.Join(dir, "prefs.json")
	if err := os.WriteFile(path, []byte(`{"captureShortcut":"F4","pinShortcut":"F3","controlPick":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := loadPrefs()
	if p.CaptureShortcut != "F4" || p.ControlPick || p.HistoryLimit != history.DefaultLimit || p.Privacy != defaultPrivacyPrefs() {
		t.Fatalf("legacy prefs = %+v", p)
	}
	p.HistoryLimit = 0
	p.Privacy = privacyPrefs{}
	p.CustomColors[2] = "#127BEE"
	p.RunAsAdmin = true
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
	t.Setenv("PINWELD_DATA_DIR", t.TempDir())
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
	if !tester.HasText("开机自启动") || tester.HasText("保存目录") {
		t.Fatalf("unexpected general page: %q", tester.Texts())
	}
	click("截图与拾取")
	click("截图包含鼠标指针")
	click("通用")
	click("开机自启动")
	if !s.openAtLogin {
		t.Fatal("startup checkbox did not enable the draft")
	}
	click("恢复本页默认")
	if s.openAtLogin || !s.draft.IncludeCursor {
		t.Fatal("general page reset did not turn off startup without affecting other drafts")
	}
	click("全局与应用内")
	if s.page != pageAppKeys || tester.HasText("截图包含鼠标指针") {
		t.Fatalf("did not navigate to shortcuts: %q", tester.Texts())
	}
	click("录制截图快捷键")
	tester.Key(ui.Alt|ui.Shift, ui.KeyB)
	wantRecorded := formatShortcutDisplay("Alt+Shift+B")
	if value := s.shortcutDraft["capture-ui"].value; value != wantRecorded || s.recording != "" {
		t.Fatalf("shortcut recording = %q, want %q, recording = %q", value, wantRecorded, s.recording)
	}
	click("保存与导出")
	if !tester.HasText("保存目录") || tester.HasText("全局快捷键") {
		t.Fatalf("unexpected output page: %q", tester.Texts())
	}
	click("恢复本页默认")
	if !s.draft.IncludeCursor || s.shortcutDraft["capture-ui"].value != wantRecorded || s.app.prefs.IncludeCursor {
		t.Fatal("switching pages or restoring output changed the other drafts or active prefs")
	}
	click("全局与应用内")
	click("恢复本页默认")
	if s.shortcutDraft["capture-ui"].value != formatShortcutDisplay(defaultCaptureShortcut) || !s.draft.IncludeCursor {
		t.Fatal("reset did not apply only to current shortcut page")
	}
	click("隐私打码")
	click("邮箱地址")
	if s.draft.Privacy.Email || !s.draft.Privacy.Phone || !s.app.prefs.Privacy.Email {
		t.Fatal("privacy checkbox did not update only the selected draft category")
	}
	click("恢复本页默认")
	if s.draft.Privacy != defaultPrivacyPrefs() || !s.draft.IncludeCursor {
		t.Fatal("privacy reset did not restore only the privacy draft")
	}
	tester.SetSize(640, 430)
	tester.Scroll(74, 200, 0, 400)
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
	o.sess.openTextEditor(o, annot{tool: toolText, from: pt{X: 150, Y: 150}, to: pt{X: 300, Y: 200}, data: textMark{boxed: true}}, -1)
	o.text.value = "备注"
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

func TestPrefsToolbarBackwardCompatible(t *testing.T) {
	t.Setenv("MYGO_ENV", "development")
	dir := t.TempDir()
	t.Setenv("PINWELD_DATA_DIR", dir)
	path := filepath.Join(dir, "prefs.json")

	// Legacy prefs without toolbarItems fall back to default compact preset.
	if err := os.WriteFile(path, []byte(`{"captureShortcut":"F4"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := loadPrefs()
	if p.ToolbarItems != nil {
		t.Fatalf("legacy prefs populated ToolbarItems: %v", p.ToolbarItems)
	}
	sel := p.toolbarSelection()
	if len(sel) != len(defaultToolbarItems()) || !sel[tbiRect] || sel[tbiLens] {
		t.Fatalf("unexpected default toolbar selection: %v", sel)
	}

	// Custom list missing mandatory items, with a retired ID and an unknown
	// future one.
	if err := os.WriteFile(path, []byte(`{"toolbarItems":["tool.lens","action.close","future.tool","tool.lens"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p = loadPrefs()
	want := []string{string(tbiSelect), string(tbiLens), string(tbiCopy), "future.tool"}
	if !reflect.DeepEqual(p.ToolbarItems, want) {
		t.Fatalf("normalized ToolbarItems = %v, want %v", p.ToolbarItems, want)
	}

	// Re-encoding the default preset without unknown IDs omits ToolbarItems.
	if got := encodeToolbarOrder(defaultToolbarOrder(), nil); got != nil {
		t.Fatalf("default order encoded as %v, want nil", got)
	}
	// Re-encoding with a prior unknown ID preserves it.
	if got := encodeToolbarOrder(defaultToolbarOrder(), p.ToolbarItems); len(got) == 0 || got[len(got)-1] != "future.tool" {
		t.Fatalf("unknown ID was not preserved: %v", got)
	}
	// Custom order is preserved rather than reset to catalog order.
	reordered := moveToolbarItem(defaultToolbarOrder(), 2, 1)
	encoded := encodeToolbarOrder(reordered, nil)
	if encoded == nil || encoded[1] != string(tbiEllipse) || encoded[2] != string(tbiRect) {
		t.Fatalf("custom order was not preserved: %v", encoded)
	}
	if norm := normalizeToolbarItems(encoded); !reflect.DeepEqual(norm, encoded) {
		t.Fatalf("normalizeToolbarItems altered custom order: got %v, want %v", norm, encoded)
	}
}

func TestShortcutSymbolDisplayAndParsing(t *testing.T) {
	// Symbol-formatted strings parse back to identical chords as canonical strings.
	for _, sample := range []string{"CmdOrCtrl+Shift+A", "CmdOrCtrl+Alt+Shift+4", "Alt+Up", "Escape", "Space", "CmdOrCtrl+Enter"} {
		canonical, ok := parseKeyChord(sample)
		if !ok {
			t.Fatalf("failed to parse canonical %q", sample)
		}
		display := canonical.formatDisplay()
		parsed, ok := parseKeyChord(display)
		if !ok || parsed != canonical {
			t.Fatalf("round-trip %q -> %q -> %+v (ok=%v), want %+v", sample, display, parsed, ok, canonical)
		}
	}
	// Saving symbol-formatted shortcuts writes canonical platform accelerators to prefs.
	p := defaultPrefs()
	if _, err := p.setShortcuts(map[string]string{
		"capture-ui": "⌘ + ⇧ + K",
		"rect":       "⌥ + B",
	}); err != nil {
		t.Fatal(err)
	}
	wantCapture := "CmdOrCtrl+Shift+K"
	if runtime.GOOS != "darwin" {
		wantCapture = "Cmd+Shift+K"
	}
	if p.CaptureShortcut != wantCapture {
		t.Fatalf("CaptureShortcut = %q, want %s", p.CaptureShortcut, wantCapture)
	}
	if p.Shortcuts["rect"] != "Alt+B" {
		t.Fatalf("rect shortcut = %q, want Alt+B", p.Shortcuts["rect"])
	}
}

func TestSettingsToolbarPage(t *testing.T) {
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("PINWELD_DATA_DIR", t.TempDir())
	s := newSettings(&app{prefs: defaultPrefs()})
	tester := ui.NewTester(s.view, 760, 1600)
	click := func(label string) {
		t.Helper()
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("截图工具栏")
	if s.page != pageToolbar || !tester.HasText("显示全部") || !tester.HasText("恢复默认精简") {
		t.Fatalf("did not navigate to toolbar settings page: %q", tester.Texts())
	}
	if slices.Contains(s.toolbarOrder, tbiLens) {
		t.Fatal("lens should start hidden in compact default")
	}
	// Reorder: move ellipse up before rect.
	click("上移椭圆")
	if s.toolbarOrder[1] != tbiEllipse || s.toolbarOrder[2] != tbiRect {
		t.Fatalf("moving ellipse up gave order %v", s.toolbarOrder[:4])
	}
	// Hide rect into "More".
	click("移至更多：矩形")
	if slices.Contains(s.toolbarOrder, tbiRect) {
		t.Fatalf("hiding rect left it in main order: %v", s.toolbarOrder)
	}
	// Add lens from "More".
	click("局部放大")
	if !slices.Contains(s.toolbarOrder, tbiLens) {
		t.Fatal("clicking checkbox did not add lens to main toolbar")
	}
	click("显示全部")
	for _, entry := range toolbarCatalog {
		if entry.settings && !slices.Contains(s.toolbarOrder, entry.id) {
			t.Fatalf("show all missed %s", entry.id)
		}
	}
	click("恢复本页默认")
	if !slices.Equal(s.toolbarOrder, defaultToolbarOrder()) {
		t.Fatalf("page reset did not restore compact default order: %v", s.toolbarOrder)
	}
	if last := s.toolbarOrder[len(s.toolbarOrder)-1]; last != tbiCopy {
		t.Fatalf("copy is not terminal after reset: %v", s.toolbarOrder)
	}
	if moved := moveToolbarItem(s.toolbarOrder, len(s.toolbarOrder)-1, 0); moved[len(moved)-1] != tbiCopy {
		t.Fatalf("copy moved off the end: %v", moved)
	}
	click("上移椭圆")
	click("局部放大")
	encoded := encodeToolbarOrder(s.toolbarOrder, s.app.prefs.ToolbarItems)
	s.app.prefs.ToolbarItems = encoded
	if err := s.app.prefs.save(); err != nil {
		t.Fatal(err)
	}
	loaded := loadPrefs()
	gotOrder := loaded.toolbarOrder()
	if gotOrder[1] != tbiEllipse || gotOrder[2] != tbiRect || !slices.Contains(gotOrder, tbiLens) {
		t.Fatalf("saved prefs did not preserve custom order and lens: %v", gotOrder)
	}

	// Verify layoutToolbar actually follows the user's custom order.
	o := testOverlay(1200, 800)
	o.sess.app = &app{prefs: loaded}
	o.sel = box{X: 100, Y: 100, W: 400, H: 240}
	tb := o.layoutToolbar()
	var ids []toolbarID
	for _, it := range tb.items {
		if it.id != "" {
			ids = append(ids, it.id)
		}
	}
	if len(ids) < 3 || ids[0] != tbiSelect || ids[1] != tbiEllipse || ids[2] != tbiRect {
		t.Fatalf("layoutToolbar did not follow custom order: %v", ids)
	}
}

func TestCapturePageAccessibilityGrantVisibility(t *testing.T) {
	s := newSettings(&app{prefs: defaultPrefs()})
	s.page = pageCapture
	tester := ui.NewTester(s.view, 760, 600)
	_, hasGrantBtn := tester.AccessByRole(ui.RoleButton, "去授权…")
	wantGrantBtn := ax.Supported() && !ax.Authorized()
	if hasGrantBtn != wantGrantBtn {
		t.Fatalf("grant button visible = %v, want %v (supported=%v, authorized=%v)", hasGrantBtn, wantGrantBtn, ax.Supported(), ax.Authorized())
	}
	if !ax.Supported() && !tester.HasText("当前系统自动支持整个窗口拾取，无需额外授予辅助功能权限。") {
		t.Fatalf("missing unsupported-platform picking note: %q", tester.Texts())
	}
}

func TestPlatformKeyHintFormatting(t *testing.T) {
	p := defaultPrefs()
	got := p.keyHint("copy")
	if runtime.GOOS == "darwin" {
		if got != "⌘C" {
			t.Fatalf("darwin keyHint(copy) = %q, want ⌘C", got)
		}
	} else {
		if got != "Ctrl+C" {
			t.Fatalf("non-darwin keyHint(copy) = %q, want Ctrl+C", got)
		}
	}
}

func TestUnderstandingTabsFollowCapabilities(t *testing.T) {
	tabs := understandingTabs()
	hasTranslate, hasCode := false, false
	for _, tab := range tabs {
		if tab.id == "translate" {
			hasTranslate = true
		}
		if tab.id == "code" {
			hasCode = true
		}
	}
	if len(tabs) < 3 || tabs[0].id != "body" || tabs[1].id != "table" || tabs[2].id != "formula" {
		t.Fatalf("unexpected base understanding tabs: %+v", tabs)
	}
	if hasTranslate != content.TranslateSupported() {
		t.Fatalf("translate tab = %v, want %v", hasTranslate, content.TranslateSupported())
	}
	if hasCode != ocr.BarcodeSupported() {
		t.Fatalf("code tab = %v, want %v", hasCode, ocr.BarcodeSupported())
	}
}

func TestTrayMenuOmitsBeautify(t *testing.T) {
	menu := (&app{prefs: defaultPrefs()}).trayMenu()
	var labels []string
	for _, item := range menu.Items() {
		if item.Label != "" {
			labels = append(labels, item.Label)
		}
		if strings.Contains(item.Label, "截图美化") || strings.Contains(item.Label, "窗口截图外观") {
			t.Fatalf("tray menu should not contain beautify or legacy window style item, got labels: %v", labels)
		}
	}
	for _, want := range []string{"截图", "图片工作台…", "设置…"} {
		if !slices.Contains(labels, want) {
			t.Fatalf("tray menu missing %q: %v", want, labels)
		}
	}
}

func TestSettingsSaveButtonDirtyState(t *testing.T) {
	// Even with non-canonical initial prefs (empty map, nil pointer), opening
	// settings must start clean with "保存全部" disabled and gray.
	initial := defaultPrefs()
	initial.Shortcuts = map[string]string{}
	initial.AutoCheckUpdate = nil
	a := &app{prefs: initial}
	s := newSettings(a)
	tester := ui.NewTester(s.view, 760, 600)

	saveInfo := func() ui.AccessInfo {
		t.Helper()
		info, ok := tester.AccessByRole(ui.RoleButton, "保存全部")
		if !ok {
			t.Fatal("save button not found")
		}
		return info
	}

	cleanInfo := saveInfo()
	if !cleanInfo.Disabled {
		t.Fatal("save button should be disabled before any changes")
	}
	if tester.HasText("已保存") {
		t.Fatal("saved indicator should not appear before saving")
	}
	cleanPixel := tester.Image().RGBAAt(int(cleanInfo.Bounds.X+4), int(cleanInfo.Bounds.Y+4))
	if int(cleanPixel.B) > int(cleanPixel.R)+30 {
		t.Fatalf("disabled save button should be gray, got pixel %+v", cleanPixel)
	}

	// Making a change enables and lights up the save button without shifting it.
	if err := tester.Click("开机自启动"); err != nil {
		t.Fatal(err)
	}
	dirtyInfo := saveInfo()
	if dirtyInfo.Disabled {
		t.Fatal("save button should be enabled after changing a setting")
	}
	dirtyPixel := tester.Image().RGBAAt(int(dirtyInfo.Bounds.X+4), int(dirtyInfo.Bounds.Y+4))
	if int(dirtyPixel.B) <= int(dirtyPixel.R)+30 {
		t.Fatalf("enabled save button should light up in accent color, got pixel %+v", dirtyPixel)
	}
	if dirtyInfo.Bounds != cleanInfo.Bounds {
		t.Fatalf("save button bounds shifted between disabled %+v and enabled %+v", cleanInfo.Bounds, dirtyInfo.Bounds)
	}

	// Reverting the change returns the save button to disabled.
	if err := tester.Click("开机自启动"); err != nil {
		t.Fatal(err)
	}
	if !saveInfo().Disabled {
		t.Fatal("save button should return to disabled when changes are reverted")
	}

	// Modifying another page's draft enables save; committing the save keeps
	// the view usable, shows "已保存", and disables save until the next edit.
	if err := tester.Click("截图与拾取"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("截图包含鼠标指针"); err != nil {
		t.Fatal(err)
	}
	if saveInfo().Disabled {
		t.Fatal("save button should be enabled after toggling include-cursor")
	}
	next, page, err := s.pending()
	if err != nil {
		t.Fatalf("pending failed on page %q: %v", page, err)
	}
	s.app.prefs = next
	s.syncSavedDraft(next, s.openAtLogin)
	tester.Frame()

	if !saveInfo().Disabled {
		t.Fatal("save button should return to disabled right after saving")
	}
	if !tester.HasText("已保存") {
		t.Fatalf("expected saved indicator after saving, texts: %q", tester.Texts())
	}

	// Another edit clears the saved indicator and re-enables save.
	if err := tester.Click("截图包含鼠标指针"); err != nil {
		t.Fatal(err)
	}
	if saveInfo().Disabled {
		t.Fatal("save button should re-enable after another edit")
	}
	if tester.HasText("已保存") {
		t.Fatal("saved indicator should clear once another edit is made")
	}
}
