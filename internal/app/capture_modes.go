package app

import (
	"errors"
	"image"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

type captureIntent struct {
	region                                              box
	constraint                                          regionConstraint
	marks                                               []annot
	watermark                                           *watermarkLayer
	window, rounded, beautify, colorPicker, fullDisplay bool
	scroll                                              bool
}

func (a *app) workbenchItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "图片工作台…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openWorkbench(nil) }}
}

func (a *app) beautifyItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "截图美化…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettingsOnPage(pageBeautify) }}
}

func (a *app) desktopIconsItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "截图时隐藏桌面图标", Type: mygo.MenuItemCheckbox, Checked: a.hideIcons,
		Click: func(item *mygo.MenuItem, _ *mygo.Window) {
			a.hideIcons = item.Checked
			a.setupMenu()
			if a.tray != nil {
				a.tray.SetMenu(a.trayMenu())
			}
		}}
}

func (s *session) selectDisplay(o *overlay) {
	s.resetCaptureMode(false)
	s.sel, s.hasSel = o.viewArea(), true
	if o.shot != nil {
		s.sel, s.fullDisplay = displayBox(o.shot.Display), true
	}
}

// selectAll picks the whole display, unless a picture is being edited or a
// privacy mask already fixes the base: both keep the selection they have.
func (s *session) selectAll(o *overlay) {
	if s.project != nil || hasRedaction(s.annots.list) {
		return
	}
	s.selectDisplay(o)
}

func (s *session) resetCaptureMode(window bool) {
	s.controlPick = nil
	if s.hasSel || len(s.annots.list) != 0 {
		s.resetSelection()
	}
	s.region, s.fullDisplay, s.windowOnly = regionConstraint{}, false, window
	s.mode = modeIdle
	s.useTool(toolSelect)
}

func (s *session) captureKey(o *overlay, event ui.InputEvent) bool {
	return s.captureAction(o, s.app.keys().shortcutAction(scopeCapture, event))
}

func (s *session) captureAction(o *overlay, action string) bool {
	if s.mode != modeIdle {
		return false
	}
	if s.pickColor {
		switch action {
		case "confirm", "pick-color":
			s.takeColor(o)
		case "cancel":
			s.close()
		}
		return true
	}
	if hasRedaction(s.annots.list) {
		switch action {
		case "region", "window", "display", "last-region", "refresh", "hide-icons", "rounded":
			s.flash("打码后底图只作输出；要重新截取，请先撤销打码。")
			return true
		}
	}
	switch action {
	case "region":
		s.resetCaptureMode(false)
		o.trackWindow()
	case "window":
		s.resetCaptureMode(true)
		o.trackWindow()
	case "display":
		s.selectDisplay(o)
	case "last-region":
		region := s.app.lastRegion
		if region.empty() || !s.regionVisible(region) || !region.covers(s.area()) {
			s.flash("上次区域不在当前显示器上")
			return true
		}
		s.resetCaptureMode(false)
		s.sel, s.hasSel = region, true
	case "refresh", "hide-icons":
		if slices.ContainsFunc(s.annots.list, func(mark annot) bool { return mark.tool == toolRepair }) {
			s.flash("请先撤销智能擦除，再刷新截图。")
			return true
		}
		if action == "hide-icons" {
			if !screen.HideDesktopIconsSupported() {
				s.flash("当前系统暂不支持在截图时自动隐藏桌面图标")
				return true
			}
			s.app.hideIcons = !s.app.hideIcons
			s.app.setupMenu()
			if s.app.tray != nil {
				s.app.tray.SetMenu(s.app.trayMenu())
			}
		}
		intent := captureIntent{region: s.sel, constraint: s.region, marks: s.annots.list, watermark: s.activeWatermark(), window: s.windowOnly, rounded: s.rounded, beautify: s.beautify, fullDisplay: s.fullDisplay, scroll: s.scrollIntent}
		a := s.app
		s.close()
		a.freezeIntent(intent)
	case "rounded":
		s.rounded = !s.rounded
	default:
		return false
	}
	s.refresh(nil)
	return true
}

func rebakeRefreshed(shots []screen.Shot, intent captureIntent) {
	s := &session{region: intent.constraint}
	s.sel = intent.region
	for index := range shots {
		s.overlays = append(s.overlays, &overlay{shot: &shots[index]})
	}
	for index, mark := range intent.marks {
		switch mark.tool {
		case toolBlur:
			mark.data = mark.mosaic().withPixels(bakeBlur(mark, shots), false)
		case toolMosaic:
			finishMosaic(s, &mark)
		case toolLens:
			finishLens(s, &mark)
		}
		intent.marks[index] = mark
	}
}

func (a *app) activeWindowItem() *mygo.MenuItem {
	return a.shortcutItem("window-ui", "一键截图活动窗口", func(*mygo.MenuItem, *mygo.Window) { a.captureActiveWindow() })
}

func (a *app) captureActiveWindow() {
	if a.capturing || a.sess != nil {
		return
	}
	a.cancelDelay()
	if a.captureDenied {
		a.askCapturePermission()
		return
	}
	pid := screen.FrontmostPID()
	a.captureWindow(func() (screen.Window, error) {
		windows, err := screen.Windows()
		if err != nil {
			return screen.Window{}, err
		}
		if window, ok := activeWindow(windows, pid); ok {
			return window, nil
		}
		return screen.Window{}, errors.New("前台应用没有可截图的窗口")
	})
}

func activeWindow(windows []screen.Window, pid int) (screen.Window, bool) {
	for _, window := range windows {
		if pid > 0 && window.PID == pid && window.ID != 0 && window.Layer == 0 && window.Alpha > 0 && !window.Bounds.Empty() {
			return window, true
		}
	}
	return screen.Window{}, false
}

func (a *app) captureWindow(target func() (screen.Window, error)) {
	out, cursor := a.localOutput(), a.prefs.IncludeCursor
	a.capturing = true
	go func() {
		var img *image.RGBA
		var scale float64
		var project *captureProject
		window, err := target()
		if err == nil {
			img, scale, err = screen.CaptureWindow(window, cursor)
		}
		if err == nil {
			// Window capture copies immediately and has no capture toolbar,
			// so it keeps the original pixels.
			project = flatProject(img, scale)
		}
		var copyErr error
		if err == nil {
			data, encodeErr := encodePNGFast(img)
			copyErr = encodeErr
			if copyErr == nil {
				copyErr = mygo.Clipboard.WriteImage(data)
			}
			if copyErr == nil {
				go mygo.Clipboard.Flush()
			}
		}
		mygo.RunOnMain(func() {
			a.captureFinished()
			if errors.Is(err, screen.ErrDenied) {
				a.captureDenied = true
				a.askCapturePermission()
				return
			}
			if err != nil {
				a.notify("窗口截图失败", err.Error())
				return
			}
			a.finishOutput(&renderJob{skipRegion: true}, img, nil, project, "窗口截图", out)
			if copyErr != nil {
				a.notify("已截取窗口，复制失败", copyErr.Error())
			}
		})
	}()
}

func (a *app) captureFinished() {
	a.capturing = false
	for _, pinned := range a.pins {
		pinned.syncVisibility()
	}
}

func (a *app) startColorPick() {
	if !a.capturing && a.sess == nil {
		a.cancelDelay()
		a.freezeIntent(captureIntent{colorPicker: true})
	}
}
