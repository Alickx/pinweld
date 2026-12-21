package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/ax"
	"pinweld/internal/history"
	"pinweld/internal/screen"
)

// app is what the tray, the shortcuts and the windows act on.
type app struct {
	sess *session
	// capturing says the displays are being frozen, before the capture's
	// windows exist: a second shortcut while it does is ignored.
	capturing     bool
	captureDenied bool
	captureGuide  *capturePermissionGuide
	pins          []*pin
	pinSpace      pinWorkspace
	tray          *mygo.Tray
	// prefs are the settings in effect, and settings the window showing
	// them, nil while it is closed.
	prefs          prefs
	settings       *settings
	history        *historyWindow
	historyStore   *history.Store
	historyJobs    sync.WaitGroup
	delay          *captureDelay
	lastRegion     box
	lastRegionPath string
	regionWrite    localWrite
	colorWrite     localWrite
	styleWrite     localWrite
	styleMu        sync.Mutex
	annotColors    [toolCount]ui.Color
	annotStyles    [toolCount]toolStyleMemory
	copiedAnnot    *annot
	pastedMarks    int
	workbench      *imageWorkbench
	colorDesk      *colorDesk
	colorsPicked   []ui.Color
	pickedWrite    localWrite
	hideIcons      bool
	ocrLanguage    string
	scroll         *scrollCapture
	understanding  *understandingWindow
	updater        *updateController
	reclaimMu      sync.Mutex
	reclaimTimer   *time.Timer
}

// session is one capture: a window on every display, showing it frozen,
// with one editor between them.
type session struct {
	tabletInk *overlay
	app       *app
	overlays  []*overlay
	active    *overlay
	// wins are the windows on screen as the capture began, for picking one
	// with a click; the capture's own windows come after and are left out.
	wins     []screen.Window
	frontPID int
	editor
	axOK        bool
	axAt        time.Time
	axHover     *controlQuery
	controlPick *controlQuery
	axRetry     bool
	replay      *captureReplay
	region      regionConstraint
	dimensions  *dimensionForm
	blurBusy    bool
	project     *captureProject
	whiteboard  bool
	// canvas is how a whiteboard is shown: fitted, or zoomed and panned by
	// the user to look at a part of it.
	canvas boardView
	// boardPastes counts the pictures put on the board, so that a run of
	// pastes steps rather than stacks.
	boardPastes int
	boardPanAt  pt
	// importing and copying guard the slow clipboard and disk work of a
	// board; clipboardStop stops watching the clipboard when it closes.
	importing, copying bool
	saving, pinning    bool
	clipboardStop      func()
	pinned             *pin
	windowCapture      bool
	rounded            bool
	beautify           bool
	windowOnly         bool
	fullDisplay        bool
	ocrSequence        uint64
	pickColor          bool
	scrollIntent       bool
	textResize         *textBoxResize
}

// activate makes o the overlay that takes the pointer and the keys. A text
// box drag or edit keeps focus in the window that owns it.
func (s *session) activate(o *overlay) {
	if s == nil || o == nil {
		return
	}
	if s.active != nil && s.active != o && (s.active.text != nil || s.textResize != nil || (s.mode == modeDraw && s.cur != nil && s.cur.tool == toolText) ||
		(s.numEdit != nil && s.numEdit.owner == s.active) || s.watermarkInputFocused(s.active)) {
		return
	}
	if s.active == o {
		return
	}
	s.active = o
	// The keys go to the window the pointer is in, as its tools follow the
	// pointer.
	if o.win != nil {
		o.win.Focus()
	}
}

// pointing tells the other overlays that the pointer is in o now: only the
// overlay under it shows a crosshair, a loupe or what a click would pick.
func (s *session) pointing(o *overlay) {
	for _, other := range s.overlays {
		if other == o || other.win == nil {
			continue
		}
		if !other.ptrKnown && !other.hasHover {
			continue
		}
		other.ptrKnown = false
		other.hasHover, other.hoverWin = false, nil
		other.control = nil
		other.win.Invalidate()
	}
}

// area returns what the capture can cover: the work areas of its displays,
// together.
func (s *session) area() box {
	out := box{}
	for _, o := range s.overlays {
		out = out.union(o.viewArea())
	}
	return out
}

// refresh redraws every overlay but one, as a selection that spans displays
// changes under all of them.
func (s *session) refresh(except *overlay) {
	for _, o := range s.overlays {
		if o != except && o.win != nil {
			o.win.Invalidate()
		}
	}
}

// toolbarHost returns the overlay the toolbar belongs to: the one showing
// the most of the selection.
func (s *session) toolbarHost() *overlay {
	var best *overlay
	most := float32(0)
	for _, o := range s.overlays {
		if o.shot == nil || o.win == nil {
			continue
		}
		visible := o.viewArea().intersected(s.sel)
		if a := visible.W * visible.H; a > most {
			best, most = o, a
		}
	}
	if best == nil {
		return s.active
	}
	return best
}

// labelHost returns the overlay that shows the top-left corner of the
// selection, which shows its size, or the toolbar's when none does.
func (s *session) labelHost() *overlay {
	at := pt{X: s.sel.X, Y: s.sel.Y}
	for _, o := range s.overlays {
		if o.shot != nil && o.viewArea().contains(at) {
			return o
		}
	}
	return s.toolbarHost()
}

// anchor is the display the picture of the selection is built at the scale
// of: the one holding its top-left corner.
func (s *session) anchor() *overlay {
	at := pt{X: s.sel.X, Y: s.sel.Y}
	for _, o := range s.overlays {
		if o.shot != nil && displayBox(o.shot.Display).contains(at) {
			return o
		}
	}
	if len(s.overlays) > 0 {
		return s.overlays[0]
	}
	return nil
}

// pixelSize returns the size of the picture the selection exports, in
// pixels: the size of its points at the scale of the display it starts on.
func (s *session) pixelSize() (w, h int) {
	scale := s.outputScale()
	return max(int(round32(s.sel.W, scale)), 1), max(int(round32(s.sel.H, scale)), 1)
}

// compose assembles the pixels of a part of the screen at scale, from the
// frozen picture of every display.
func (s *session) compose(sel box, scale float64) *image.RGBA {
	return compose(sel, scale, s.shots())
}

// close takes the capture away, on every display.
func (s *session) close() {
	if s == nil {
		return
	}
	if s.clipboardStop != nil {
		s.clipboardStop()
		s.clipboardStop = nil
	}
	s.textResize = nil
	if s.pinned != nil {
		s.pinned.endAnnotations(s)
		return
	}
	if s.app != nil && s.app.sess == s {
		s.app.sess = nil
		s.app.rememberColors(s.colors)
		s.app.rememberWatermarkText(s.watermark.Text)
	}
	s.clearAllNumeric()
	for _, o := range s.overlays {
		o.text = nil
		o.bmp, o.loupe = nil, nil
		o.shot = nil
		if o.win != nil {
			o.win.Close()
			o.win = nil
		}
	}
	s.overlays = nil
	s.axHover = nil
	s.axRetry = false
	if s.app != nil {
		s.app.scheduleMemoryReclaim()
	}
}

// Run starts the app: its menu, its tray icon and its shortcuts, then the
// main loop.
func Run() error {
	tuneRuntimeMemory()
	waitForRelaunchParent()
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	a := &app{prefs: loadPrefs(), pinSpace: newPinWorkspace()}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	// The app lives in the menu bar / system tray: closing the last window, as
	// a capture does, leaves it running when a tray icon is active. If no tray
	// could be created (for example on Linux without a StatusNotifier host),
	// closing the last window quits cleanly instead of leaving a hidden process.
	mygo.App.OnWindowAllClosed(func() {
		if a.tray == nil && a.sess == nil && !a.capturing && a.delay == nil {
			mygo.App.Quit()
		}
	})
	mygo.App.OnActivate(a.reopen)
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitPinWorkspace() })
	mygo.App.OnQuitCanceled(a.resumePinWorkspace)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		a.cancelDelay()
		a.stopMemoryReclaim()
		if a.updater != nil {
			a.updater.stop()
		}
		if a.sess != nil {
			a.rememberColors(a.sess.colors)
		}
		a.historyJobs.Wait()
	})
	mygo.App.WhenReady(func() {
		if a.applyAdminStart() {
			return
		}
		if dir, err := dataDir(); err == nil {
			a.historyStore = history.New(filepath.Join(dir, "history"))
			a.loadRegion(filepath.Join(dir, "last-region.json"))
			loadJSON(filepath.Join(dir, "annot-colors.json"), &a.annotColors)
			a.annotStyles = loadAnnotStyles(filepath.Join(dir, annotStylesFile))
			loadJSON(filepath.Join(dir, colorHistoryFile), &a.colorsPicked)
			a.colorsPicked = a.colorsPicked[:min(len(a.colorsPicked), colorHistoryLimit)]
			a.loadPinWorkspace(dir)
		} else {
			a.loadPinWorkspace("")
		}
		a.updater = newUpdateController(a)
		a.setupMenu()
		a.setupTray()
		a.setupShortcuts()
		a.syncOCREngine()
		a.updater.start()
		if a.tray == nil {
			a.openSettings()
		}
		// A capture right away makes the app easy to look at while it is
		// built: PINWELD_CAPTURE_ON_START=1 go run ., in a development build
		// only, so that a packaged app starts on the user's terms.
		if mygo.IsDev() {
			if os.Getenv("PINWELD_CAPTURE_ON_START") != "" {
				time.AfterFunc(800*time.Millisecond, func() { mygo.RunOnMain(a.capture) })
			}
			if os.Getenv("PINWELD_HISTORY_ON_START") != "" {
				a.openHistory()
			}
		}
	})
	return mygo.App.Run()
}

func (a *app) reopen(hasVisibleWindows bool) {
	if !hasVisibleWindows && a.sess == nil && !a.capturing && a.delay == nil {
		a.openSettings()
	}
}

// setupMenu sets the app's menu on macOS, where the global menu bar sits at
// the top of the screen. On Windows and Linux, calling mygo.App.SetMenu
// attaches a menu bar to every regular window (Settings, History, etc.), which
// is redundant for a tray-driven screenshot utility.
func (a *app) setupMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{
			Label: "文件",
			Submenu: []*mygo.MenuItem{
				a.shortcutItem("capture-ui", "截图", a.onCapture),
				a.activeWindowItem(), a.scrollItem(), a.understandingItem(), a.whiteboardItem(), a.repeatItem(), a.delayItem(),
				a.shortcutItem("pin-ui", "粘贴为贴图", a.onPastePin),
				a.pinDeskItem(),
				a.shortcutItem("show-history", "截图历史…", a.onHistory),
				a.workbenchItem(), a.beautifyItem(), a.colorDeskItem(), a.desktopIconsItem(), a.ocrLanguageItem(),
				{Label: "控件级识别", Type: mygo.MenuItemCheckbox, Checked: a.prefs.ControlPick, Click: a.onControlPick},
				mygo.Separator(),
				a.unlockPinsItem(),
				{Label: "关闭所有贴图", Click: a.onClosePins},
				mygo.Separator(),
				a.shortcutItem("show-settings", "设置…", a.onSettings),
				a.checkUpdatesItem(),
				mygo.Separator(),
				{Role: mygo.RoleClose},
			},
		},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleWindowMenu},
	})
	mygo.App.SetMenu(menu)
}

// setupTray puts the app's icon in the menu bar, with the actions it offers
// while no window is open.
func (a *app) setupTray() {
	icon, err := trayIconPNG()
	if err != nil {
		log.Println("tray icon:", err)
		return
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             mainTrayID,
		Icon:           icon,
		IconIsTemplate: true,
		ToolTip:        "Pinweld",
		Menu:           a.trayMenu(),
	})
	if err != nil {
		log.Println("tray:", err)
		return
	}
	a.tray = tray
	if runtime.GOOS == "windows" {
		startWindowsTrayRecovery()
		return
	}
	// macOS lays the menu bar out after the item is made, and an item made
	// before that keeps an empty button: setting the icon again once the bar
	// has its room shows it.
	time.AfterFunc(600*time.Millisecond, func() {
		mygo.App.WhenReady(func() { tray.SetIcon(icon, true) })
	})
}

func (a *app) trayMenu() *mygo.Menu {
	items := []*mygo.MenuItem{
		a.shortcutItem("capture-ui", "截图", a.onCapture),
		a.whiteboardItem(), a.repeatItem(), a.delayItem(),
		a.shortcutItem("pin-ui", "粘贴为贴图", a.onPastePin),
		a.pinDeskItem(),
		{Label: "截图历史…", Click: a.onHistory},
		a.workbenchItem(), a.colorDeskItem(),
	}
	if screen.HideDesktopIconsSupported() {
		items = append(items, a.desktopIconsItem())
	}
	items = append(items,
		a.ocrLanguageItem(),
		mygo.Separator(),
		a.unlockPinsItem(),
		&mygo.MenuItem{Label: "关闭所有贴图", Click: a.onClosePins},
		a.shortcutItem("show-settings", "设置…", a.onSettings),
		a.checkUpdatesItem(),
		mygo.Separator(),
		&mygo.MenuItem{Role: mygo.RoleQuit},
	)
	return mygo.NewMenu(items)
}

// setupShortcuts registers the global keys for capture, clipboard pinning and repeat.
func (a *app) setupShortcuts() {
	for index, key := range shortcutKeys(a.prefs) {
		if key == "" {
			continue
		}
		if err := a.registerShortcut(key, index); err != nil {
			log.Printf("shortcut %s: %v", key, err)
		}
	}
}

func shortcutKeys(p prefs) [4]string {
	var keys [4]string
	for index, id := range globalShortcutIDs {
		keys[index] = p.shortcut(id)
	}
	return keys
}

func (a *app) registerShortcut(key string, index int) error {
	action := [4]func(){a.capture, a.pasteAsPin, a.repeatCapture, a.captureActiveWindow}[index]
	return mygo.GlobalShortcut.Register(key, func() {
		if !a.recordRegisteredShortcut(key) {
			action()
		}
	})
}

func (a *app) shortcutItem(id, label string, action func(*mygo.MenuItem, *mygo.Window)) *mygo.MenuItem {
	key := a.prefs.shortcut(id)
	return &mygo.MenuItem{Label: label, Accelerator: key, Click: func(item *mygo.MenuItem, win *mygo.Window) {
		if !a.recordRegisteredShortcut(key) {
			action(item, win)
		}
	}}
}

func (a *app) recordRegisteredShortcut(key string) bool {
	setting := a.settings
	if key == "" || setting == nil || setting.recording == "" || setting.win == nil || !setting.win.IsFocused() {
		return false
	}
	setting.recordShortcut(formatShortcutDisplay(key))
	return true
}

func (a *app) refreshShortcutViews() {
	if a.sess != nil {
		a.sess.refresh(nil)
	}
	for _, pinned := range a.pins {
		if pinned.win != nil {
			pinned.win.Invalidate()
		}
	}
	if a.scroll != nil && a.scroll.win != nil {
		a.scroll.win.Invalidate()
	}
	if a.understanding != nil && a.understanding.win != nil {
		a.understanding.win.Invalidate()
	}
}

// onCapture is the menu's and the tray's capture item.
func (a *app) onCapture(*mygo.MenuItem, *mygo.Window) { a.capture() }

// onControlPick turns picking the control inside a window, rather than the
// window, on or off.
func (a *app) onControlPick(it *mygo.MenuItem, _ *mygo.Window) {
	if a.settings != nil && a.settings.saving {
		it.SetChecked(a.prefs.ControlPick)
		return
	}
	a.prefs.ControlPick = it.Checked
	if a.prefs.ControlPick && ax.Supported() && !ax.Authorized() {
		ax.Request()
	}
	if err := a.prefs.save(); err != nil {
		log.Println("prefs:", err)
	}
}

// onPastePin is the menu's and the tray's pin-from-clipboard item.
func (a *app) onPastePin(*mygo.MenuItem, *mygo.Window) { a.pasteAsPin() }

// onSettings opens the window of the settings.
func (a *app) onSettings(*mygo.MenuItem, *mygo.Window) { a.openSettings() }

func (a *app) checkUpdatesItem() *mygo.MenuItem {
	label := "检查更新…"
	if a.updater != nil {
		snap := a.updater.snapshot()
		switch {
		case snap.InstalledVersion != "":
			label = fmt.Sprintf("重启以更新（%s）…", formatVersionTag(snap.InstalledVersion))
		case snap.AvailableVersion != "":
			label = fmt.Sprintf("有可用更新（%s）…", formatVersionTag(snap.AvailableVersion))
		}
	}
	return &mygo.MenuItem{Label: label, Click: a.onCheckUpdates}
}

func (a *app) onCheckUpdates(*mygo.MenuItem, *mygo.Window) {
	if a.updater == nil {
		a.updater = newUpdateController(a)
	}
	a.updater.checkManual()
}

func (a *app) refreshUpdateUI() {
	a.setupMenu()
	if a.tray != nil {
		a.tray.SetMenu(a.trayMenu())
	}
	if a.settings != nil && a.settings.win != nil {
		a.settings.win.Invalidate()
	}
}

// onClosePins closes every pinned picture.
func (a *app) onClosePins(*mygo.MenuItem, *mygo.Window) {
	pins := append([]*pin(nil), a.pins...)
	for _, p := range pins {
		p.close()
	}
}

// workArea returns the bounds used to place the scrolling capture panel,
// keeping it clear of the menu bar and Dock on macOS.
func workArea(d screen.Display) image.Rectangle {
	if runtime.GOOS != "darwin" {
		return d.Bounds
	}
	for _, sd := range mygo.Screen.Displays() {
		if sd.ID != int64(d.ID) {
			continue
		}
		wa := sd.WorkArea
		area := image.Rect(wa.X, wa.Y, wa.X+wa.Width, wa.Y+wa.Height)
		if area.Dx() > 0 && area.Dy() > 0 {
			return area.Intersect(d.Bounds)
		}
	}
	return d.Bounds
}

// capture freezes the displays and shows the selection over them, or closes
// the capture that is already under way. Freezing takes the main thread for
// more than a tenth of a second, so it runs behind it.
func (a *app) capture() {
	if a.cancelDelay() {
		return
	}
	if a.sess != nil {
		if a.sess.whiteboard {
			a.sess.active.win.Focus()
			return
		}
		a.sess.close()
		return
	}
	if a.scroll != nil {
		a.scroll.win.Focus()
		return
	}
	a.freeze(box{})
}

func (a *app) freeze(region box) {
	a.freezeIntent(captureIntent{region: region})
}

func (a *app) freezeIntent(intent captureIntent) {
	if a.capturing || a.sess != nil || a.scroll != nil {
		return
	}
	if a.captureDenied {
		a.askCapturePermission()
		return
	}
	a.capturing = true
	go textFontChoices()
	options := screen.Options{IncludeCursor: a.prefs.IncludeCursor && !intent.colorPicker, HideDesktopIcons: a.hideIcons}
	var hidden []*mygo.Window
	if intent.colorPicker && a.colorDesk != nil && a.colorDesk.win != nil && a.colorDesk.win.IsVisible() {
		a.colorDesk.win.Hide()
		hidden = append(hidden, a.colorDesk.win)
	}
	if desk := a.pinSpace.desk; desk != nil && desk.win != nil && desk.win.IsVisible() {
		desk.win.Hide()
		hidden = append(hidden, desk.win)
	}
	hidPins := false
	for _, pinned := range a.pins {
		if pinned.win != nil && pinned.win.IsVisible() {
			if id := screen.WindowID(pinned.win.NativeHandle()); id != 0 {
				options.ExcludeWindows = append(options.ExcludeWindows, id)
			}
			pinned.win.Hide()
			hidPins = true
		}
	}
	go func() {
		if len(hidden) > 0 || hidPins {
			time.Sleep(80 * time.Millisecond)
		}
		shots, err := captureScreens(options)
		var wins []screen.Window
		var winsErr error
		if err == nil {
			wins, winsErr = screen.Windows()
			toolbarIcons()
			if len(intent.marks) > 0 {
				rebakeRefreshed(shots, intent)
			}
		}
		mygo.RunOnMain(func() {
			a.captureFinished()
			for _, win := range hidden {
				if !win.IsDestroyed() {
					win.ShowInactive()
				}
			}
			a.showCaptureIntent(shots, wins, err, winsErr, intent)
		})
	}()
}

// showCapture puts the frozen displays over the screen, on the main thread,
// once the freeze behind it is done.
func (a *app) showCapture(shots []screen.Shot, wins []screen.Window, err, winsErr error, region box) {
	a.showCaptureIntent(shots, wins, err, winsErr, captureIntent{region: region})
}

func (a *app) showCaptureIntent(shots []screen.Shot, wins []screen.Window, err, winsErr error, intent captureIntent) {
	if err != nil {
		log.Printf("capture: %v", err)
		if errors.Is(err, screen.ErrDenied) {
			a.captureDenied = true
			a.askCapturePermission()
			return
		}
		a.notify("截图失败", err.Error())
		return
	}
	s := &session{app: a, frontPID: screen.FrontmostPID(), region: intent.constraint, rounded: intent.rounded, beautify: intent.beautify, windowOnly: intent.window, pickColor: intent.colorPicker}
	s.scrollIntent = intent.scroll
	s.editor = a.newEditor()
	if intent.watermark.active() {
		s.watermarkOn = true
		s.watermark = intent.watermark.normalized()
	}
	s.axOK = a.prefs.ControlPick && ax.Authorized()
	if winsErr == nil {
		s.wins = wins
	} else {
		log.Println("window list:", winsErr)
	}
	a.sess = s
	for _, shot := range shots {
		s.overlays = append(s.overlays, newOverlay(s, shot, shot.Display.Bounds))
	}
	if region := intent.region; !region.empty() {
		if intent.fullDisplay {
			for _, shot := range shots {
				if displayBox(shot.Display) == region {
					s.sel, s.hasSel, s.fullDisplay = region, true, true
				}
			}
		}
		if s.fullDisplay || region.covers(s.area()) && s.regionVisible(region) {
			s.sel, s.hasSel, s.annots.list = region, true, intent.marks
		} else {
			s.flash("上次区域已不在当前显示器上，请重新框选")
		}
	}
	for _, o := range s.overlays {
		o.open()
	}
	if intent.scroll {
		s.flash("框选网页正文或其他滚动区域，按回车打开长截图面板")
		s.refresh(nil)
	}
}

func (a *app) newEditor() editor {
	styles := a.snapshotAnnotStyles()
	return editor{
		color:        palette[0],
		width:        defaultStrokeWidth,
		fontSize:     defaultFontSize,
		block:        styles[toolMosaic].mosaicOrDefault(),
		blurStrength: styles[toolBlur].blurOrDefault(),
		moving:       -1,
		snap:         true,
		colors:       a.annotColors,
		styles:       styles,
		swatches:     a.prefs.swatches(),
		watermark:    a.rememberedWatermark(),
	}
}

// pasteAsPin pins the picture the clipboard holds, where the pointer is.
// forgetPin drops a closed pin from the app's list.
func (a *app) forgetPin(p *pin) {
	for i, q := range a.pins {
		if q == p {
			copy(a.pins[i:], a.pins[i+1:])
			a.pins[len(a.pins)-1] = nil
			a.pins = a.pins[:len(a.pins)-1]
			if desk := a.pinSpace.desk; desk != nil {
				desk.chosen.Remove(p.id)
			}
			p.img, p.source, p.project, p.bmp, p.thumb = nil, nil, nil, nil, nil
			a.pinsChanged()
			a.scheduleMemoryReclaim()
			return
		}
	}
}

// saveDir is where a screenshot goes by default: the pictures folder of the
// user, or their home folder when there is none.
func (a *app) saveDir() string {
	if a.prefs.SaveDir != "" {
		return a.prefs.SaveDir
	}
	return defaultSaveDir()
}

func defaultSaveDir() string {
	if dir, err := os.UserHomeDir(); err == nil {
		screens := filepath.Join(dir, "Screenshots")
		if _, err := os.Stat(screens); err == nil {
			return screens
		}
		pictures := filepath.Join(dir, "Pictures")
		if _, err := os.Stat(pictures); err == nil {
			return pictures
		}
		return dir
	}
	return "."
}

// notify tells the user what happened, in a notification where the system
// shows them.
func (a *app) notify(title, body string) {
	go func() {
		n := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body})
		if err := n.Show(); err != nil {
			log.Printf("%s: %s", title, body)
		}
	}()
}

// toRGBA converts an image to RGBA, without copying a picture that already
// is one.
func toRGBA(img image.Image) *image.RGBA {
	if m, ok := img.(*image.RGBA); ok {
		return m
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out.SetRGBA(x, y, color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(bl >> 8), A: uint8(a >> 8)})
		}
	}
	return out
}

// trayIconPNG draws the app's menu bar icon: four corner marks around a
// dot, as a screenshot tool marks a region, black and transparent for macOS
// to tint, at 32 pixels for a Retina menu bar.
func trayIconPNG() ([]byte, error) {
	const size = 32
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	black := color.NRGBA{A: 255}
	set := func(x, y int) {
		if x < 0 || y < 0 || x >= size || y >= size {
			return
		}
		img.SetNRGBA(x, y, black)
	}
	// The corner marks: heavy enough to read at 16 points.
	const arm, thick, edge = 9, 3, 5
	for t := 0; t < thick; t++ {
		for a := 0; a < arm; a++ {
			set(edge+a, edge+t)
			set(edge+t, edge+a)
			set(size-1-edge-a, edge+t)
			set(size-1-edge-t, edge+a)
			set(edge+a, size-1-edge-t)
			set(edge+t, size-1-edge-a)
			set(size-1-edge-a, size-1-edge-t)
			set(size-1-edge-t, size-1-edge-a)
		}
	}
	// The dot in the middle, what the marks pick.
	for y := 14; y < 18; y++ {
		for x := 14; x < 18; x++ {
			set(x, y)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode tray icon: %w", err)
	}
	return buf.Bytes(), nil
}
