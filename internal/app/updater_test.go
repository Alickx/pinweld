package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.2", "0.1.2", 0},
		{"v0.1.2", "0.1.2", 0},
		{"0.1.10", "0.1.2", 1},
		{"0.1.2", "0.2.0", -1},
		{"0.2.0-beta.1", "0.2.0", -1},
		{"0.2.0-beta.2", "0.2.0-beta.10", -1},
		{"1.0.0", "0.9.9", 1},
	}
	for _, tc := range cases {
		if got := compareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestShouldPromptMatrix(t *testing.T) {
	cases := []struct {
		name    string
		trigger updateTrigger
		version string
		skipped string
		muted   string
		want    bool
	}{
		{"launch fresh", triggerLaunch, "0.2.0", "", "", true},
		{"auto fresh", triggerAuto, "0.2.0", "", "", true},
		{"manual fresh", triggerManual, "0.2.0", "", "", true},

		// Skip this version: neither launch nor auto prompts for same or older,
		// but next newer version prompts again, and manual always prompts.
		{"launch skipped same", triggerLaunch, "0.2.0", "0.2.0", "", false},
		{"auto skipped same", triggerAuto, "0.2.0", "0.2.0", "", false},
		{"launch skipped older", triggerLaunch, "0.1.9", "0.2.0", "", false},
		{"launch newer than skipped", triggerLaunch, "0.2.1", "0.2.0", "", true},
		{"auto newer than skipped", triggerAuto, "0.2.1", "0.2.0", "", true},
		{"manual overrides skip", triggerManual, "0.2.0", "0.2.0", "", true},

		// Mute ("不提示"): auto check suppresses same version in current session,
		// launch hook STILL prompts, newer version breaks mute, manual always prompts.
		{"auto muted same", triggerAuto, "0.2.0", "", "0.2.0", false},
		{"launch ignores mute", triggerLaunch, "0.2.0", "", "0.2.0", true},
		{"auto newer than mute", triggerAuto, "0.2.1", "", "0.2.0", true},
		{"manual overrides mute", triggerManual, "0.2.0", "", "0.2.0", true},

		// Empty version never prompts.
		{"empty version", triggerManual, "", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldPrompt(tc.trigger, tc.version, tc.skipped, tc.muted); got != tc.want {
				t.Fatalf("shouldPrompt(%v, %q, %q, %q) = %v, want %v",
					tc.trigger, tc.version, tc.skipped, tc.muted, got, tc.want)
			}
		})
	}
}

func TestUpdateControllerSkipAndMuteLifecycle(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("PINWELD_DATA_DIR", dir)

	var (
		mu       sync.Mutex
		latest   = "0.2.0"
		prompted []string
		doneCh   = make(chan struct{}, 10)
	)

	makeController := func() *updateController {
		a := &app{prefs: defaultPrefs()}
		c := newUpdateController(a)
		c.launchDelay = time.Millisecond
		c.interval = time.Hour
		c.backend = updateBackend{
			currentVersion: func() string { return "0.1.2" },
			updaterEnabled: func() bool { return true },
			checkMyGo: func(context.Context) (*updateRelease, error) {
				mu.Lock()
				ver := latest
				mu.Unlock()
				return &updateRelease{
					Version:    ver,
					Notes:      "release notes " + ver,
					ReleaseURL: releasePageURL(ver),
					CanInstall: true,
					Install:    func(context.Context, func(int64, int64)) error { return nil },
				}, nil
			},
			now:       func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) },
			runOnMain: func(fn func()) { fn() },
			onPrompt: func(trigger updateTrigger, rel *updateRelease) {
				mu.Lock()
				prompted = append(prompted, rel.Version)
				mu.Unlock()
				doneCh <- struct{}{}
			},
			onStatusChange: func() {},
		}
		return c
	}

	// 1) Launch check finds v0.2.0 and prompts.
	c1 := makeController()
	c1.runCheck(context.Background(), triggerLaunch)
	if len(prompted) != 1 || prompted[0] != "0.2.0" {
		t.Fatalf("expected initial launch prompt for 0.2.0, got %v", prompted)
	}

	// 2) User chooses "不提示": subsequent periodic auto check in same session does NOT prompt.
	c1.muteVersion("0.2.0")
	c1.runCheck(context.Background(), triggerAuto)
	if len(prompted) != 1 {
		t.Fatalf("muted version should not prompt on auto check, got %v", prompted)
	}

	// 3) App restarts (new controller reads disk state): launch hook MUST prompt again because
	// "不提示" is session-only and not persisted as skipped.
	c2 := makeController()
	c2.runCheck(context.Background(), triggerLaunch)
	if len(prompted) != 2 || prompted[1] != "0.2.0" {
		t.Fatalf("launch hook after restart should prompt muted version again, got %v", prompted)
	}

	// 4) User chooses "跳过此版本": persisted to updater.json.
	c2.skipVersion("0.2.0")
	if _, err := os.Stat(filepath.Join(dir, updaterStateFile)); err != nil {
		t.Fatalf("expected updater.json to be written: %v", err)
	}

	// 5) After another restart, neither launch hook nor auto check prompts for v0.2.0.
	c3 := makeController()
	c3.runCheck(context.Background(), triggerLaunch)
	c3.runCheck(context.Background(), triggerAuto)
	if len(prompted) != 2 {
		t.Fatalf("skipped version should not prompt after restart, got %v", prompted)
	}

	// 6) Next version v0.3.0 releases -> both launch and auto resume prompting.
	mu.Lock()
	latest = "0.3.0"
	mu.Unlock()
	c3.runCheck(context.Background(), triggerAuto)
	if len(prompted) != 3 || prompted[2] != "0.3.0" {
		t.Fatalf("newer version after skipped should prompt, got %v", prompted)
	}
}

func TestCheckGitHubLatestRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tag_name": "v0.2.0",
			"body": "新增自动更新功能",
			"html_url": "https://github.com/Alickx/pinweld/releases/tag/v0.2.0",
			"draft": false,
			"prerelease": false
		}`))
	}))
	defer srv.Close()

	rel, err := checkGitHubLatestRelease(context.Background(), srv.URL, "0.1.2", srv.Client())
	if err != nil {
		t.Fatalf("checkGitHubLatestRelease error: %v", err)
	}
	if rel == nil || rel.Version != "0.2.0" || rel.CanInstall || !strings.Contains(rel.Notes, "自动更新") {
		t.Fatalf("unexpected release: %+v", rel)
	}

	// Same or newer current version returns nil.
	rel, err = checkGitHubLatestRelease(context.Background(), srv.URL, "0.2.0", srv.Client())
	if err != nil || rel != nil {
		t.Fatalf("expected up-to-date nil release, got %+v, %v", rel, err)
	}
}

func TestUpdateWindowUIActionsAndFallback(t *testing.T) {
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("PINWELD_DATA_DIR", t.TempDir())

	var (
		openedURL    string
		installed    bool
		relaunchCh   = make(chan struct{}, 1)
		allowInstall = make(chan struct{})
	)
	a := &app{prefs: defaultPrefs()}
	c := newUpdateController(a)
	c.backend = updateBackend{
		currentVersion: func() string { return "0.1.2" },
		openExternal: func(url string) error {
			openedURL = url
			return nil
		},
		relaunch:       func() { relaunchCh <- struct{}{} },
		now:            time.Now,
		runOnMain:      func(fn func()) { fn() },
		onStatusChange: func() {},
	}

	// Case 1: Available update with Skip / Ignore / Install buttons.
	rel := &updateRelease{
		Version:    "0.2.0",
		Notes:      "- 支持自动检测更新\n- 支持国内失败跳转手动下载",
		ReleaseURL: "https://github.com/Alickx/pinweld/releases/tag/v0.2.0",
		CanInstall: true,
		Install: func(_ context.Context, progress func(int64, int64)) error {
			<-allowInstall
			if progress != nil {
				progress(50, 100)
				progress(100, 100)
			}
			installed = true
			return nil
		},
	}
	w := newUpdateWindow(c)
	w.kind = updateViewAvailable
	w.release = rel
	w.version = rel.Version
	tester := ui.NewTester(w.view, 520, 380)
	if !tester.HasText("发现新版本 v0.2.0") || !tester.HasText("跳过此版本") || !tester.HasText("不提示") || !tester.HasText("更新并重启") {
		t.Fatalf("available view missing expected texts: %q", tester.Texts())
	}

	// Click "不提示" -> sets mutedVersion without setting SkippedVersion.
	if err := tester.Click("不提示"); err != nil {
		t.Fatal(err)
	}
	if c.mutedVersion != "0.2.0" || c.state.SkippedVersion != "" {
		t.Fatalf("mute state = %q, skipped = %q", c.mutedVersion, c.state.SkippedVersion)
	}

	// Click "跳过此版本" -> persists SkippedVersion.
	if err := tester.Click("跳过此版本"); err != nil {
		t.Fatal(err)
	}
	if c.state.SkippedVersion != "0.2.0" {
		t.Fatalf("expected skipped 0.2.0, got %q", c.state.SkippedVersion)
	}

	// Case 2: Error fallback view -> clicking "手动下载" opens release page.
	w.kind = updateViewError
	w.errTitle = "自动更新失败"
	w.errDetail = "dial tcp: i/o timeout"
	tester = ui.NewTester(w.view, 520, 380)
	if !tester.HasText("手动下载") || !tester.HasText("dial tcp: i/o timeout") {
		t.Fatalf("error view missing fallback UI: %q", tester.Texts())
	}
	if err := tester.Click("手动下载"); err != nil {
		t.Fatal(err)
	}
	if openedURL != rel.ReleaseURL {
		t.Fatalf("openedURL = %q, want %q", openedURL, rel.ReleaseURL)
	}

	// Case 3: Choosing to update installs and relaunches automatically without
	// showing another dialog that asks whether to restart now or later, and the
	// update window must allow closing so App.Relaunch / App.Quit is not blocked.
	w.kind = updateViewAvailable
	w.release = rel
	w.version = rel.Version
	c.win = w
	var closeBlockedOnRelaunch bool
	c.backend.relaunch = func() {
		ev := &mygo.CloseEvent{}
		w.handleClose(ev)
		closeBlockedOnRelaunch = ev.DefaultPrevented()
		relaunchCh <- struct{}{}
	}
	tester = ui.NewTester(w.view, 520, 380)
	if err := tester.Click("更新并重启"); err != nil {
		t.Fatal(err)
	}
	close(allowInstall)
	select {
	case <-relaunchCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for automatic relaunch after install")
	}
	if !installed {
		t.Fatalf("expected update to be installed")
	}
	if closeBlockedOnRelaunch {
		t.Fatalf("update window blocked OnClose during automatic relaunch (kind=%d)", w.kind)
	}
	if w.kind != updateViewRestarting {
		t.Fatalf("window kind after install = %d, want updateViewRestarting (%d)", w.kind, updateViewRestarting)
	}
	if got := c.snapshot().InstalledVersion; got != rel.Version {
		t.Fatalf("installed version = %q, want %q", got, rel.Version)
	}

	// Case 4: Install failure opens error view with GitHub release fallback.
	failRel := &updateRelease{
		Version:    "0.2.1",
		ReleaseURL: releasePageURL("0.2.1"),
		CanInstall: true,
		Install: func(context.Context, func(int64, int64)) error {
			return errors.New("connection reset by peer")
		},
	}
	errDone := make(chan struct{})
	c.backend.runOnMain = func(fn func()) {
		fn()
		if w.kind == updateViewError {
			select {
			case errDone <- struct{}{}:
			default:
			}
		}
	}
	_ = installed
	c.install(failRel)
	select {
	case <-errDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for install error")
	}
	if w.kind != updateViewError || !strings.Contains(w.errDetail, "connection reset") {
		t.Fatalf("expected error view after failed install, got kind=%d detail=%q", w.kind, w.errDetail)
	}
}

func TestSettingsUpdatePageAndPrefsCompat(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("PINWELD_DATA_DIR", dir)

	// Legacy prefs without autoCheckUpdate should default to true.
	if err := os.WriteFile(filepath.Join(dir, "prefs.json"), []byte(`{"captureShortcut":"F4"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := loadPrefs()
	if !p.autoCheckUpdate() {
		t.Fatalf("legacy prefs should default autoCheckUpdate to true")
	}

	// Saving AutoCheckUpdate = false persists cleanly.
	p.AutoCheckUpdate = boolPtr(false)
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(); got.autoCheckUpdate() {
		t.Fatalf("saved autoCheckUpdate=false was not persisted")
	}

	// Settings UI update page displays skipped version and lets user clear it.
	a := &app{prefs: defaultPrefs()}
	a.updater = newUpdateController(a)
	a.updater.backend.runOnMain = func(fn func()) { fn() }
	a.updater.backend.onStatusChange = func() {}
	a.updater.skipVersion("0.2.0")

	s := newSettings(a)
	s.page = pageUpdate
	tester := ui.NewTester(s.view, 760, 600)
	if !tester.HasText("检查更新") || !tester.HasText("当前已跳过版本 v0.2.0") {
		t.Fatalf("settings update page missing expected texts: %q", tester.Texts())
	}
	if err := tester.Click("清除跳过记录"); err != nil {
		t.Fatal(err)
	}
	if snap := a.updater.snapshot(); snap.SkippedVersion != "" {
		t.Fatalf("expected skipped version cleared, got %q", snap.SkippedVersion)
	}
}

// Regression test: when download reaches 100%, the update window enters
// updateViewInstalling and prevents accidental closing while files are being
// verified/replaced. Once Install finishes, the window must leave
// updateViewInstalling and allow closing before App.Relaunch runs; otherwise
// MyGo's prepareQuit cancels both App.Relaunch and tray App.Quit, leaving the
// app stuck on "正在安装..." until force-killed.
func TestUpdateInstallUnblocksWindowCloseForRelaunchAndQuit(t *testing.T) {
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("PINWELD_DATA_DIR", t.TempDir())

	a := &app{prefs: defaultPrefs()}
	c := newUpdateController(a)

	var (
		mainMu        sync.Mutex
		entering      = make(chan struct{})
		finishInstall = make(chan struct{})
		relaunchCh    = make(chan bool, 2)
		savedProgress func(int64, int64)
	)

	w := newUpdateWindow(c)
	c.win = w
	c.backend = updateBackend{
		currentVersion: func() string { return "0.3.3" },
		relaunch: func() {
			// Simulate mygo.App.Relaunch() -> prepareQuit() closing every open window.
			ev := &mygo.CloseEvent{}
			w.handleClose(ev)
			relaunchCh <- !ev.DefaultPrevented()
		},
		now: time.Now,
		runOnMain: func(fn func()) {
			mainMu.Lock()
			defer mainMu.Unlock()
			fn()
		},
		onStatusChange: func() {},
	}

	rel := &updateRelease{
		Version:    "0.3.4",
		ReleaseURL: releasePageURL("0.3.4"),
		CanInstall: true,
		Install: func(_ context.Context, progress func(int64, int64)) error {
			savedProgress = progress
			progress(50, 100)
			progress(100, 100)
			close(entering)
			<-finishInstall
			return nil
		},
	}

	w.kind = updateViewAvailable
	w.release = rel
	w.version = rel.Version
	c.install(rel)

	select {
	case <-entering:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for updateViewInstalling state")
	}

	// While installation is actively running, closing the window is prevented.
	mainMu.Lock()
	if w.kind != updateViewInstalling {
		mainMu.Unlock()
		t.Fatalf("kind during install = %d, want updateViewInstalling (%d)", w.kind, updateViewInstalling)
	}
	midClose := &mygo.CloseEvent{}
	w.handleClose(midClose)
	mainMu.Unlock()
	if !midClose.DefaultPrevented() {
		t.Fatal("expected OnClose to prevent closing while installation is actively running")
	}

	// Let Install finish: relaunch must run with an unblocked window close.
	close(finishInstall)
	select {
	case allowed := <-relaunchCh:
		if !allowed {
			t.Fatal("OnClose prevented closing during automatic relaunch after install completed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for automatic relaunch")
	}

	mainMu.Lock()
	if w.kind != updateViewRestarting {
		mainMu.Unlock()
		t.Fatalf("kind after install = %d, want updateViewRestarting (%d)", w.kind, updateViewRestarting)
	}
	// A subsequent user quit (e.g. tray "退出") must also not be blocked.
	quitClose := &mygo.CloseEvent{}
	w.handleClose(quitClose)
	mainMu.Unlock()
	if quitClose.DefaultPrevented() {
		t.Fatal("OnClose prevented quit after install completed")
	}

	// A stale progress callback after install completes must not flip the window
	// back to updateViewInstalling.
	if savedProgress != nil {
		savedProgress(100, 100)
	}
	mainMu.Lock()
	if w.kind != updateViewRestarting {
		mainMu.Unlock()
		t.Fatalf("stale progress changed kind to %d, want updateViewRestarting (%d)", w.kind, updateViewRestarting)
	}
	// Restarting view renders fallback actions and allows manual retry of relaunch.
	tester := ui.NewTester(w.view, 520, 380)
	if !tester.HasText("正在重启以完成 v0.3.4 更新…") || !tester.HasText("立即重启") || !tester.HasText("关闭") {
		mainMu.Unlock()
		t.Fatalf("restarting view missing expected texts: %q", tester.Texts())
	}
	if err := tester.Click("立即重启"); err != nil {
		mainMu.Unlock()
		t.Fatal(err)
	}
	mainMu.Unlock()
	select {
	case allowed := <-relaunchCh:
		if !allowed {
			t.Fatal("manual relaunch click was blocked by OnClose")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for manual relaunch click")
	}

	// Defense-in-depth: even if kind were ever updateViewInstalling after
	// c.installing became false, OnClose must still not block closing/quitting.
	mainMu.Lock()
	w.kind = updateViewInstalling
	staleClose := &mygo.CloseEvent{}
	w.handleClose(staleClose)
	mainMu.Unlock()
	if staleClose.DefaultPrevented() {
		t.Fatal("OnClose prevented closing even though controller is no longer installing")
	}

	// Error after reaching updateViewInstalling must also unblock closing.
	failDone := make(chan struct{})
	c.backend.runOnMain = func(fn func()) {
		mainMu.Lock()
		defer mainMu.Unlock()
		fn()
		if w.kind == updateViewError {
			select {
			case failDone <- struct{}{}:
			default:
			}
		}
	}
	failRel := &updateRelease{
		Version:    "0.3.5",
		ReleaseURL: releasePageURL("0.3.5"),
		CanInstall: true,
		Install: func(_ context.Context, progress func(int64, int64)) error {
			progress(100, 100)
			return errors.New("signature verify failed")
		},
	}
	c.install(failRel)
	select {
	case <-failDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for install failure view")
	}
	mainMu.Lock()
	errClose := &mygo.CloseEvent{}
	w.handleClose(errClose)
	mainMu.Unlock()
	if errClose.DefaultPrevented() {
		t.Fatal("OnClose prevented closing after install failed")
	}
}
