package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/netproxy"
	"pinweld/internal/fileutil"
)

const (
	githubRepo         = "Alickx/pinweld"
	githubReleasesURL  = "https://github.com/" + githubRepo + "/releases/latest"
	githubLatestAPIURL = "https://api.github.com/repos/" + githubRepo + "/releases/latest"
	updaterStateFile   = "updater.json"
	fallbackAppVersion = "0.1.2"

	updateLaunchDelay    = 8 * time.Second
	updateCheckInterval  = 24 * time.Hour
	updateRetryInterval  = time.Hour
	updateBusyRetryDelay = 15 * time.Second
	updateAPITimeout     = 20 * time.Second
)

// updateTrigger distinguishes why an update check was started.
type updateTrigger uint8

const (
	triggerLaunch updateTrigger = iota // App startup hook check
	triggerAuto                        // Periodic background check (every 24h / resume)
	triggerManual                      // User-initiated check from tray, menu, or settings
)

// updateRelease describes a newer version discovered from either the signed
// MyGo update feed or the GitHub Releases API fallback.
type updateRelease struct {
	Version    string
	Notes      string
	ReleaseURL string
	CanInstall bool
	Install    func(ctx context.Context, progress func(downloaded, total int64)) error
}

// updateState is persisted to updater.json under dataDir().
type updateState struct {
	SkippedVersion string    `json:"skippedVersion,omitempty"`
	LastCheckAt    time.Time `json:"lastCheckAt,omitempty"`
}

// updateBackend abstracts platform/network side effects for deterministic tests.
type updateBackend struct {
	currentVersion func() string
	updaterEnabled func() bool
	checkMyGo      func(ctx context.Context) (*updateRelease, error)
	checkGitHubAPI func(ctx context.Context, current string) (*updateRelease, error)
	relaunch       func()
	openExternal   func(url string) error
	writeClipboard func(text string) error
	now            func() time.Time
	runOnMain      func(fn func())
	isBusy         func() bool
	onPrompt       func(trigger updateTrigger, rel *updateRelease)
	onStatusChange func()
}

// updateController coordinates launch/periodic/manual update checks, persistent
// skip state, session-scoped mute state, and the update dialog window.
type updateController struct {
	app     *app
	backend updateBackend

	launchDelay time.Duration
	interval    time.Duration
	retryDelay  time.Duration
	busyDelay   time.Duration

	mu               sync.Mutex
	loaded           bool
	started          bool
	stopped          bool
	state            updateState
	mutedVersion     string
	available        *updateRelease
	installedVersion string
	checking         bool
	installing       bool
	failedAt         time.Time
	launchChecked    bool
	timer            *time.Timer
	busyTimer        *time.Timer
	pendingRelease   *updateRelease
	pendingTrigger   updateTrigger
	checkCancel      context.CancelFunc
	installCancel    context.CancelFunc
	powerOff         func()
	win              *updateWindow
}

func newUpdateController(a *app) *updateController {
	c := &updateController{
		app:         a,
		launchDelay: updateLaunchDelay,
		interval:    updateCheckInterval,
		retryDelay:  updateRetryInterval,
		busyDelay:   updateBusyRetryDelay,
	}
	c.backend = defaultUpdateBackend(a, c)
	configureUpdateController(c)
	return c
}

func defaultUpdateBackend(a *app, c *updateController) updateBackend {
	return updateBackend{
		currentVersion: currentAppVersion,
		updaterEnabled: mygo.Updater.Enabled,
		checkMyGo:      checkMyGoUpdate,
		checkGitHubAPI: func(ctx context.Context, current string) (*updateRelease, error) {
			return checkGitHubLatestRelease(ctx, githubLatestAPIURL, current, nil)
		},
		relaunch:     func() { mygo.App.Relaunch() },
		openExternal: mygo.Shell.OpenExternal,
		writeClipboard: func(text string) error {
			mygo.Clipboard.WriteText(text)
			return nil
		},
		now:       time.Now,
		runOnMain: mygo.RunOnMain,
		isBusy: func() bool {
			return a != nil && (a.sess != nil || a.capturing)
		},
		onPrompt: func(_ updateTrigger, rel *updateRelease) {
			c.openAvailableWindow(rel)
		},
		onStatusChange: func() {
			if a != nil {
				a.refreshUpdateUI()
			}
		},
	}
}

func currentAppVersion() string {
	if v := normalizeVersion(mygo.App.Version()); v != "" {
		return v
	}
	return fallbackAppVersion
}

func normalizeVersion(v string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
}

func formatVersionTag(v string) string {
	v = normalizeVersion(v)
	if v == "" {
		return ""
	}
	return "v" + v
}

func releasePageURL(version string) string {
	if tag := formatVersionTag(version); tag != "" {
		return "https://github.com/" + githubRepo + "/releases/tag/" + tag
	}
	return githubReleasesURL
}

// compareSemver compares two semantic version strings (with optional leading "v").
// Returns -1 if a < b, 0 if a == b, and 1 if a > b.
func compareSemver(a, b string) int {
	a = normalizeVersion(a)
	b = normalizeVersion(b)
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	ar, apre, _ := strings.Cut(a, "-")
	br, bpre, _ := strings.Cut(b, "-")
	if c := compareVersionFields(ar, br); c != 0 {
		return c
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	}
	return compareVersionFields(apre, bpre)
}

func compareVersionFields(a, b string) int {
	af, bf := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(af) || i < len(bf); i++ {
		var x, y string
		if i < len(af) {
			x = af[i]
		}
		if i < len(bf) {
			y = bf[i]
		}
		xn, xerr := strconv.Atoi(x)
		yn, yerr := strconv.Atoi(y)
		switch {
		case x == y:
			continue
		case x == "":
			return -1
		case y == "":
			return 1
		case xerr == nil && yerr == nil:
			if xn < yn {
				return -1
			}
			if xn > yn {
				return 1
			}
		case xerr == nil:
			return -1
		case yerr == nil:
			return 1
		default:
			return strings.Compare(x, y)
		}
	}
	return 0
}

// shouldPrompt decides whether a discovered version should open the update
// dialog for the given trigger:
//   - Manual checks always prompt.
//   - Launch-hook checks respect persisted SkippedVersion, but ignore session mute.
//   - Periodic auto checks respect both SkippedVersion and session mutedVersion.
func shouldPrompt(trigger updateTrigger, version, skipped, muted string) bool {
	version = normalizeVersion(version)
	if version == "" {
		return false
	}
	if trigger == triggerManual {
		return true
	}
	if skipped = normalizeVersion(skipped); skipped != "" && compareSemver(version, skipped) <= 0 {
		return false
	}
	if trigger == triggerAuto {
		if muted = normalizeVersion(muted); muted != "" && compareSemver(version, muted) <= 0 {
			return false
		}
	}
	return true
}

func checkMyGoUpdate(ctx context.Context) (*updateRelease, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil || up == nil {
		return nil, err
	}
	ver := normalizeVersion(up.Version)
	return &updateRelease{
		Version:    ver,
		Notes:      strings.TrimSpace(up.Notes),
		ReleaseURL: releasePageURL(ver),
		CanInstall: true,
		Install:    up.Install,
	}, nil
}

type githubLatestReleasePayload struct {
	TagName    string `json:"tag_name"`
	Name       string `json:"name"`
	Body       string `json:"body"`
	HTMLURL    string `json:"html_url"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func checkGitHubLatestRelease(ctx context.Context, endpoint, current string, client *http.Client) (*updateRelease, error) {
	if client == nil {
		transport := netproxy.Transport().Clone()
		transport.ResponseHeaderTimeout = updateAPITimeout
		client = &http.Client{Transport: transport, Timeout: updateAPITimeout}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "pinweld-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("更新服务返回状态 %s", resp.Status)
	}
	var payload githubLatestReleasePayload
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&payload); err != nil {
		return nil, fmt.Errorf("解析版本信息失败: %w", err)
	}
	if payload.Draft || payload.Prerelease {
		return nil, nil
	}
	ver := normalizeVersion(payload.TagName)
	if ver == "" {
		return nil, errors.New("更新信息缺少有效版本号")
	}
	if current != "" && compareSemver(ver, current) <= 0 {
		return nil, nil
	}
	url := strings.TrimSpace(payload.HTMLURL)
	if url == "" {
		url = releasePageURL(ver)
	}
	return &updateRelease{
		Version:    ver,
		Notes:      strings.TrimSpace(payload.Body),
		ReleaseURL: url,
		CanInstall: false,
	}, nil
}

func (c *updateController) statePath() (string, error) {
	dir, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, updaterStateFile), nil
}

func (c *updateController) loadLocked() {
	if c.loaded {
		return
	}
	c.loaded = true
	path, err := c.statePath()
	if err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var st updateState
	if err := json.Unmarshal(data, &st); err != nil {
		log.Println("updater state:", err)
		return
	}
	st.SkippedVersion = normalizeVersion(st.SkippedVersion)
	c.state = st
}

func (c *updateController) saveState(st updateState) {
	path, err := c.statePath()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Println("updater state dir:", err)
		return
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	if err := fileutil.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		log.Println("updater state save:", err)
	}
}

func (c *updateController) autoCheckEnabled() bool {
	if c.app == nil {
		return true
	}
	return c.app.prefs.autoCheckUpdate()
}

// start arms the launch-hook check and system resume listener.
func (c *updateController) start() {
	c.mu.Lock()
	if c.started || c.stopped {
		c.mu.Unlock()
		return
	}
	c.loadLocked()
	c.started = true
	c.mu.Unlock()

	c.powerOff = mygo.Power.OnResume(func() {
		c.schedule()
	})
	c.schedule()
}

// stop cancels pending timers and in-flight network requests on app exit.
func (c *updateController) stop() {
	c.mu.Lock()
	c.stopped = true
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if c.busyTimer != nil {
		c.busyTimer.Stop()
		c.busyTimer = nil
	}
	checkCancel := c.checkCancel
	installCancel := c.installCancel
	powerOff := c.powerOff
	c.powerOff = nil
	c.mu.Unlock()

	if checkCancel != nil {
		checkCancel()
	}
	if installCancel != nil {
		installCancel()
	}
	if powerOff != nil {
		powerOff()
	}
}

// syncAutoCheck updates the background timer after settings change.
func (c *updateController) syncAutoCheck() {
	c.schedule()
}

func (c *updateController) schedule() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if !c.started || c.stopped || c.checking || c.installing || c.installedVersion != "" || !c.autoCheckEnabled() {
		return
	}
	if !c.launchChecked {
		wait := c.launchDelay
		if wait <= 0 {
			wait = time.Millisecond
		}
		c.timer = time.AfterFunc(wait, func() { c.check(triggerLaunch) })
		return
	}
	wait := nextAutoCheckDelay(c.state.LastCheckAt, c.failedAt, c.interval, c.retryDelay, c.backend.now())
	c.timer = time.AfterFunc(wait, func() { c.check(triggerAuto) })
}

func nextAutoCheckDelay(lastCheck, failedAt time.Time, interval, retry time.Duration, now time.Time) time.Duration {
	if interval <= 0 {
		interval = updateCheckInterval
	}
	if retry <= 0 {
		retry = updateRetryInterval
	}
	if lastCheck.After(now) {
		lastCheck = now
	}
	due := lastCheck.Add(interval)
	if !failedAt.IsZero() {
		if failedAt.After(now) {
			failedAt = now
		}
		if retryDue := failedAt.Add(min(interval, retry)); retryDue.After(due) {
			due = retryDue
		}
	}
	wait := due.Sub(now)
	if wait < time.Second {
		return time.Second
	}
	return wait
}

// checkManual is triggered by the user from tray, menu, or settings.
func (c *updateController) checkManual() {
	c.check(triggerManual)
}

func (c *updateController) check(trigger updateTrigger) {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.loadLocked()
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	if trigger == triggerLaunch {
		c.launchChecked = true
	}
	if c.installedVersion != "" {
		rel := c.available
		ver := c.installedVersion
		c.mu.Unlock()
		c.runOnMain(func() {
			c.setWindowRestarting(rel, ver)
			c.relaunch()
		})
		return
	}
	if c.installing {
		c.mu.Unlock()
		if trigger == triggerManual {
			c.runOnMain(c.focusWindow)
		}
		return
	}
	if c.checking {
		c.mu.Unlock()
		if trigger == triggerManual {
			c.runOnMain(c.openCheckingWindow)
		}
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.checking = true
	c.checkCancel = cancel
	c.mu.Unlock()

	if trigger == triggerManual {
		c.runOnMain(c.openCheckingWindow)
	}

	go c.runCheck(ctx, trigger)
}

func (c *updateController) runCheck(ctx context.Context, trigger updateTrigger) {
	rel, err := c.fetchLatest(ctx)
	canceled := ctx.Err() != nil

	c.mu.Lock()
	c.loadLocked()
	c.checking = false
	c.checkCancel = nil
	if canceled || c.stopped {
		c.mu.Unlock()
		c.schedule()
		return
	}
	var persist *updateState
	now := c.backend.now()
	if err != nil {
		c.failedAt = now
	} else {
		c.failedAt = time.Time{}
		c.state.LastCheckAt = now
		st := c.state
		persist = &st
		if rel != nil {
			c.available = rel
		} else {
			c.available = nil
		}
	}
	skipped := c.state.SkippedVersion
	muted := c.mutedVersion
	c.mu.Unlock()

	if persist != nil {
		c.saveState(*persist)
	}
	c.notifyStatusChange()
	c.schedule()

	if err != nil {
		log.Printf("updater: check (%d) failed: %v", trigger, err)
		if trigger == triggerManual {
			c.runOnMain(func() {
				c.openErrorWindow(nil, "检查更新失败", err.Error())
			})
		}
		return
	}

	if rel == nil {
		if trigger == triggerManual {
			c.runOnMain(c.openUpToDateWindow)
		}
		return
	}

	if !shouldPrompt(trigger, rel.Version, skipped, muted) {
		return
	}
	c.dispatchPrompt(trigger, rel)
}

func (c *updateController) fetchLatest(ctx context.Context) (*updateRelease, error) {
	current := c.currentVersion()
	if c.backend.updaterEnabled != nil && c.backend.updaterEnabled() && c.backend.checkMyGo != nil {
		rel, err := c.backend.checkMyGo(ctx)
		if err == nil {
			return rel, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Fallback to GitHub Releases API when the signed manifest is missing or
		// unreachable (for example, before a release carries update manifests).
		if c.backend.checkGitHubAPI != nil {
			if apiRel, apiErr := c.backend.checkGitHubAPI(ctx, current); apiErr == nil {
				return apiRel, nil
			}
		}
		return nil, err
	}
	if c.backend.checkGitHubAPI != nil {
		return c.backend.checkGitHubAPI(ctx, current)
	}
	return nil, errors.New("未配置可用的更新源")
}

func (c *updateController) dispatchPrompt(trigger updateTrigger, rel *updateRelease) {
	if trigger != triggerManual && c.backend.isBusy != nil && c.backend.isBusy() {
		c.mu.Lock()
		if !c.stopped {
			c.pendingRelease = rel
			c.pendingTrigger = trigger
			if c.busyTimer != nil {
				c.busyTimer.Stop()
			}
			wait := c.busyDelay
			if wait <= 0 {
				wait = updateBusyRetryDelay
			}
			c.busyTimer = time.AfterFunc(wait, c.flushPendingPrompt)
		}
		c.mu.Unlock()
		return
	}
	c.runOnMain(func() {
		if c.backend.onPrompt != nil {
			c.backend.onPrompt(trigger, rel)
		}
	})
}

func (c *updateController) flushPendingPrompt() {
	c.mu.Lock()
	rel := c.pendingRelease
	trigger := c.pendingTrigger
	c.pendingRelease = nil
	c.busyTimer = nil
	stopped := c.stopped
	c.mu.Unlock()
	if stopped || rel == nil {
		return
	}
	c.dispatchPrompt(trigger, rel)
}

// skipVersion persists the skipped version so neither launch nor periodic checks
// remind about it again until a newer version is published.
func (c *updateController) skipVersion(version string) {
	version = normalizeVersion(version)
	if version == "" {
		return
	}
	c.mu.Lock()
	c.loadLocked()
	c.state.SkippedVersion = version
	st := c.state
	c.mu.Unlock()

	c.saveState(st)
	c.notifyStatusChange()
}

// clearSkippedVersion removes any persisted skipped version.
func (c *updateController) clearSkippedVersion() {
	c.mu.Lock()
	c.loadLocked()
	if c.state.SkippedVersion == "" {
		c.mu.Unlock()
		return
	}
	c.state.SkippedVersion = ""
	st := c.state
	c.mu.Unlock()

	c.saveState(st)
	c.notifyStatusChange()
}

// muteVersion suppresses periodic auto-check prompts for this version during the
// current app session only. On the next launch (launch-hook check), the user will
// be reminded again.
func (c *updateController) muteVersion(version string) {
	version = normalizeVersion(version)
	if version == "" {
		return
	}
	c.mu.Lock()
	c.mutedVersion = version
	c.mu.Unlock()
	c.notifyStatusChange()
}

func (c *updateController) cancelActive() {
	c.mu.Lock()
	checkCancel := c.checkCancel
	installCancel := c.installCancel
	c.mu.Unlock()
	if checkCancel != nil {
		checkCancel()
	}
	if installCancel != nil {
		installCancel()
	}
}

// install starts downloading and installing rel through mygo.Updater.
func (c *updateController) install(rel *updateRelease) {
	if rel == nil {
		return
	}
	if !rel.CanInstall || rel.Install == nil {
		c.openManualDownload(rel.ReleaseURL)
		return
	}
	c.mu.Lock()
	if c.stopped || c.installing {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.installing = true
	c.installCancel = cancel
	c.mu.Unlock()

	c.runOnMain(func() { c.setWindowDownloading(rel, 0, 0) })

	go func() {
		if err := rel.Install(ctx, func(downloaded, total int64) {
			c.runOnMain(func() {
				if !c.isInstalling() {
					return
				}
				if total > 0 && downloaded >= total {
					c.setWindowInstalling(rel)
				} else {
					c.setWindowDownloading(rel, downloaded, total)
				}
			})
		}); err != nil {
			canceled := ctx.Err() != nil
			c.mu.Lock()
			c.installing = false
			c.installCancel = nil
			c.mu.Unlock()
			if canceled {
				c.runOnMain(func() { c.openAvailableWindow(rel) })
				return
			}
			log.Printf("updater: install %s failed: %v", rel.Version, err)
			c.runOnMain(func() {
				c.openErrorWindow(rel, "自动更新失败", err.Error())
			})
			return
		}
		if ctx.Err() != nil {
			c.mu.Lock()
			c.installing = false
			c.installCancel = nil
			c.mu.Unlock()
			c.runOnMain(func() { c.openAvailableWindow(rel) })
			return
		}
		c.mu.Lock()
		c.installing = false
		c.installCancel = nil
		c.installedVersion = rel.Version
		stopped := c.stopped
		c.mu.Unlock()
		c.notifyStatusChange()
		if stopped {
			return
		}
		// Install has replaced the app. Leave updateViewInstalling before
		// relaunching so the window's OnClose guard does not cancel App.Relaunch.
		c.runOnMain(func() {
			c.setWindowRestarting(rel, rel.Version)
			c.relaunch()
		})
	}()
}

// openManualDownload opens the GitHub Release page in the default browser and
// falls back to copying the URL to the clipboard if launching the browser fails.
func (c *updateController) openManualDownload(targetURL string) string {
	if strings.TrimSpace(targetURL) == "" {
		targetURL = githubReleasesURL
	}
	if c.backend.openExternal != nil {
		if err := c.backend.openExternal(targetURL); err == nil {
			return ""
		}
	}
	if c.backend.writeClipboard != nil {
		if err := c.backend.writeClipboard(targetURL); err == nil {
			return "无法自动打开浏览器，已将下载链接复制到剪贴板：" + targetURL
		}
	}
	return "无法自动打开浏览器，请手动访问：" + targetURL
}

func (c *updateController) isInstalling() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.installing
}

func (c *updateController) relaunch() {
	if c.backend.relaunch != nil {
		c.backend.relaunch()
	}
}

func (c *updateController) currentVersion() string {
	if c.backend.currentVersion != nil {
		if v := normalizeVersion(c.backend.currentVersion()); v != "" {
			return v
		}
	}
	return fallbackAppVersion
}

type updateStatusSnapshot struct {
	CurrentVersion   string
	AvailableVersion string
	InstalledVersion string
	SkippedVersion   string
	LastCheckAt      time.Time
	Checking         bool
	Installing       bool
}

func (c *updateController) snapshot() updateStatusSnapshot {
	c.mu.Lock()
	c.loadLocked()
	snap := updateStatusSnapshot{
		CurrentVersion:   c.currentVersion(),
		InstalledVersion: c.installedVersion,
		SkippedVersion:   c.state.SkippedVersion,
		LastCheckAt:      c.state.LastCheckAt,
		Checking:         c.checking,
		Installing:       c.installing,
	}
	if c.available != nil && (c.state.SkippedVersion == "" || compareSemver(c.available.Version, c.state.SkippedVersion) > 0) {
		snap.AvailableVersion = c.available.Version
	}
	c.mu.Unlock()
	return snap
}

func (c *updateController) runOnMain(fn func()) {
	if fn == nil {
		return
	}
	if c.backend.runOnMain != nil {
		c.backend.runOnMain(fn)
		return
	}
	fn()
}

func (c *updateController) notifyStatusChange() {
	if c.backend.onStatusChange != nil {
		c.runOnMain(c.backend.onStatusChange)
	}
}
