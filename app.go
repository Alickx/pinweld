package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"snipaste/internal/ax"
	"snipaste/internal/history"
	"snipaste/internal/screen"
)

// app is what the tray, the shortcuts and the windows act on.
type app struct {
	sess *session
	// capturing says the displays are being frozen, before the capture's
	// windows exist: a second shortcut while it does is ignored.
	capturing bool
	pins      []*pin
	tray      *mygo.Tray
	// prefs are the settings in effect, and settings the window showing
	// them, nil while it is closed.
	prefs        prefs
	settings     *settings
	history      *historyWindow
	historyStore *history.Store
	historyJobs  sync.WaitGroup
}

// session is one capture: a window on every display, showing it frozen,
// with one editor between them.
type session struct {
	app      *app
	overlays []*overlay
	active   *overlay
	// wins are the windows on screen as the capture began, for picking one
	// with a click; the capture's own windows come after and are left out.
	wins []screen.Window
	// editor is what the overlays share, and what they embed: the
	// selection in screen points, its annotations, and the tool in effect.
	*editor
	// axOK tells whether the accessibility API may be asked for the
	// controls inside windows, and axBusy that it is being asked; axAt and
	// axPoint are when and where the last answer was asked for.
	axOK    bool
	axBusy  bool
	axAt    time.Time
	axPoint pt
}

// activate makes o the overlay that takes the pointer and the keys, unless
// another one is typing: the text area of that window holds the keyboard.
func (s *session) activate(o *overlay) {
	if s == nil || o == nil {
		return
	}
	if s.active != nil && s.active != o && s.active.text != nil {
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
		other.hoverCtrl, other.ctrlLabel = box{}, ""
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
	scale := 1.0
	if a := s.anchor(); a != nil && a.shot != nil && a.shot.Display.Scale > 0 {
		scale = a.shot.Display.Scale
	}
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
	if s.app.sess == s {
		s.app.sess = nil
	}
	for _, o := range s.overlays {
		o.bmp = nil
		o.shot = nil
		if o.win != nil {
			o.win.Close()
			o.win = nil
		}
	}
	s.overlays = nil
	s.axBusy = false
}

// run starts the app: its menu, its tray icon and its shortcuts, then the
// main loop.
func run() error {
	a := &app{prefs: loadPrefs()}
	// The app lives in the menu bar: closing the last window, as a capture
	// does, leaves it running with its tray icon.
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.historyJobs.Wait() })
	mygo.App.WhenReady(func() {
		if dir, err := dataDir(); err == nil {
			a.historyStore = history.New(filepath.Join(dir, "history"))
		}
		a.setupMenu()
		a.setupTray()
		a.setupShortcuts()
		// A capture right away makes the app easy to look at while it is
		// built: SNIPASTE_CAPTURE_ON_START=1 go run .
		if os.Getenv("SNIPASTE_CAPTURE_ON_START") != "" {
			time.AfterFunc(800*time.Millisecond, func() { mygo.RunOnMain(a.capture) })
		}
		if os.Getenv("SNIPASTE_HISTORY_ON_START") != "" {
			a.openHistory()
		}
	})
	return mygo.App.Run()
}

// setupMenu sets the app's menu: the standard application menu, the
// actions of a capture, and the menus of a desktop app.
func (a *app) setupMenu() {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{
			Label: "文件",
			Submenu: []*mygo.MenuItem{
				{Label: "截图", Accelerator: a.prefs.CaptureShortcut, Click: a.onCapture},
				{Label: "粘贴为贴图", Accelerator: a.prefs.PinShortcut, Click: a.onPastePin},
				{Label: "截图历史…", Accelerator: "CmdOrCtrl+Shift+H", Click: a.onHistory},
				{Label: "控件级识别", Type: mygo.MenuItemCheckbox, Checked: a.prefs.ControlPick, Click: a.onControlPick},
				mygo.Separator(),
				{Label: "关闭所有贴图", Click: a.onClosePins},
				mygo.Separator(),
				{Label: "设置…", Accelerator: "CmdOrCtrl+,", Click: a.onSettings},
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
		ID:             "main",
		Icon:           icon,
		IconIsTemplate: true,
		ToolTip:        "Snipaste",
		Menu:           a.trayMenu(),
	})
	if err != nil {
		log.Println("tray:", err)
		return
	}
	a.tray = tray
	// macOS lays the menu bar out after the item is made, and an item made
	// before that keeps an empty button: setting the icon again once the bar
	// has its room shows it.
	time.AfterFunc(600*time.Millisecond, func() {
		mygo.App.WhenReady(func() { tray.SetIcon(icon, true) })
	})
}

func (a *app) trayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "截图", Accelerator: a.prefs.CaptureShortcut, Click: a.onCapture},
		{Label: "粘贴为贴图", Accelerator: a.prefs.PinShortcut, Click: a.onPastePin},
		{Label: "截图历史…", Click: a.onHistory},
		mygo.Separator(),
		{Label: "关闭所有贴图", Click: a.onClosePins},
		{Label: "设置…", Accelerator: "CmdOrCtrl+,", Click: a.onSettings},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
}

// setupShortcuts registers the app's global keys: capture, and pinning what
// the clipboard holds.
func (a *app) setupShortcuts() {
	if err := mygo.GlobalShortcut.Register(a.prefs.CaptureShortcut, func() { a.capture() }); err != nil {
		log.Println("shortcut capture:", err)
	}
	if err := mygo.GlobalShortcut.Register(a.prefs.PinShortcut, func() { a.pasteAsPin() }); err != nil {
		log.Println("shortcut pin:", err)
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
	if a.prefs.ControlPick && !ax.Authorized() {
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

// onClosePins closes every pinned picture.
func (a *app) onClosePins(*mygo.MenuItem, *mygo.Window) {
	pins := append([]*pin(nil), a.pins...)
	for _, p := range pins {
		p.close()
	}
}

// workArea returns the part of a display a window can cover: its bounds less
// the menu bar and the Dock, as the system reports them for the display.
func workArea(d screen.Display) image.Rectangle {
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
	if a.sess != nil {
		a.sess.close()
		return
	}
	if a.capturing {
		return
	}
	if !capturePermitted() {
		a.askPermission()
		return
	}
	a.capturing = true
	go func() {
		shots, err := captureScreens()
		wins, winsErr := screen.Windows()
		mygo.RunOnMain(func() {
			a.capturing = false
			a.showCapture(shots, wins, err, winsErr)
		})
	}()
}

// showCapture puts the frozen displays over the screen, on the main thread,
// once the freeze behind it is done.
func (a *app) showCapture(shots []screen.Shot, wins []screen.Window, err, winsErr error) {
	if err != nil {
		if errors.Is(err, screen.ErrDenied) {
			a.askPermission()
			return
		}
		a.notifyFailed("截图失败", err.Error())
		return
	}
	s := &session{app: a}
	s.editor = &editor{
		sess:     s,
		color:    palette[0],
		width:    strokeWidths[0],
		fontSize: fontSizes[1],
		block:    mosaicBlocks[1],
		moving:   -1,
		snap:     true,
	}
	// An undo brings back the selection its annotations were drawn on, so
	// the undo stack has to know the editor that holds it.
	s.editor.annots.owner = s.editor
	// Control picking is what the accessibility API answers, when the user
	// has let the app have it.
	s.axOK = a.prefs.ControlPick && ax.Authorized()
	// The windows on screen, so that a click picks one instead of dragging a
	// region over it.
	if winsErr == nil {
		s.wins = wins
	} else {
		log.Println("window list:", winsErr)
	}
	a.sess = s
	// Each overlay covers the work area of its display: the menu bar and the
	// Dock stay above any window, so the capture stops beside them. They are
	// all made before any window exists, so that the first view of one knows
	// the others.
	for _, shot := range shots {
		s.overlays = append(s.overlays, newOverlay(s, shot, workArea(shot.Display)))
	}
	for _, o := range s.overlays {
		o.open()
	}
}

// askPermission sends the user to the system's settings for screen
// recording, which macOS wants before an app sees the screen, and starts the
// app again once they have given it: macOS reports the new permission to a
// run of the app that starts after it.
func (a *app) askPermission() {
	a.notify("Snipaste 需要屏幕录制权限", "在系统设置中允许 Snipaste 录制屏幕，然后回到 Snipaste 再截图一次。")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		st, err := permissionflow.Check(permissionflow.ScreenRecording)
		if err == nil && st == permissionflow.Granted {
			return
		}
		st, err = permissionflow.Guide(ctx, permissionflow.ScreenRecording, permissionflow.GuideOptions{})
		if err != nil || st != permissionflow.Granted {
			return
		}
		if !screen.Authorized() {
			log.Println("screen recording granted: starting again")
			mygo.App.Relaunch()
		}
	}()
}

// pasteAsPin pins the picture the clipboard holds, where the pointer is.
func (a *app) pasteAsPin() {
	data := mygo.Clipboard.ReadImage()
	if len(data) == 0 {
		a.notifyFailed("剪贴板里没有图片", "复制一张图片，或者先截一张图。")
		return
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		a.notifyFailed("剪贴板里的图片读不出来", err.Error())
		return
	}
	rgba := toRGBA(img)
	at := mygo.Screen.CursorScreenPoint()
	// A picture of the screen's own pixels shows at its size on that screen.
	scale := mygo.Screen.DisplayNearestPoint(at).ScaleFactor
	p := a.pinImage(rgba, image.Pt(at.X, at.Y), scale)
	if p != nil && p.win != nil {
		p.win.Focus()
	}
}

// forgetPin drops a closed pin from the app's list.
func (a *app) forgetPin(p *pin) {
	for i, q := range a.pins {
		if q == p {
			a.pins = append(a.pins[:i], a.pins[i+1:]...)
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

// notifyFailed tells the user that something went wrong.
func (a *app) notifyFailed(title, body string) {
	a.notify(title, body)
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
