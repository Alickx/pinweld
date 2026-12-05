package app

import (
	"errors"
	"image"
	"image/color"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

type windowStyle struct {
	name            string
	isolate, shadow bool
	background      color.NRGBA
}

var windowStyles = []windowStyle{
	{name: "桌面背景"},
	{name: "透明背景，无阴影", isolate: true},
	{name: "透明背景，带阴影", isolate: true, shadow: true},
	{name: "白色背景，带阴影", isolate: true, shadow: true, background: color.NRGBA{R: 255, G: 255, B: 255, A: 255}},
	{name: "深色背景，带阴影", isolate: true, shadow: true, background: color.NRGBA{R: 31, G: 34, B: 42, A: 255}},
}

type captureIntent struct {
	region                                    box
	constraint                                regionConstraint
	marks                                     []annot
	window, rounded, colorPicker, fullDisplay bool
	scroll                                    bool
}

func (a *app) workbenchItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "图片工作台…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openWorkbench(nil) }}
}

func (a *app) beautifyItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "截图美化…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openSettingsOnPage(pageBeautify) }}
}

func (a *app) windowStyleItem() *mygo.MenuItem {
	items := make([]*mygo.MenuItem, 0, len(windowStyles))
	for _, style := range windowStyles {
		items = append(items, &mygo.MenuItem{Label: style.name, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.windowStyle = style
			a.notify("窗口截图："+style.name, "窗口拾取快捷键："+a.prefs.keyHint("window"))
		}})
	}
	return &mygo.MenuItem{Label: "窗口截图外观", Submenu: items}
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
		intent := captureIntent{region: s.sel, constraint: s.region, marks: s.annots.list, window: s.windowOnly, rounded: s.rounded, fullDisplay: s.fullDisplay, scroll: s.scrollIntent}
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

func (s *session) captureIsolated(window screen.Window) {
	a, rounded := s.app, s.rounded
	s.close()
	a.captureWindow(rounded, false, func() (screen.Window, error) { return window, nil })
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
	a.captureWindow(false, true, func() (screen.Window, error) {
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

func (a *app) captureWindow(rounded, copyResult bool, target func() (screen.Window, error)) {
	style, beautifyPrefs, out, cursor := a.windowStyle, a.prefs.Beautify, a.localOutput(), a.prefs.IncludeCursor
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
			// The window styles chosen from the menu are explicit, and win over
			// the global screenshot look; the plain desktop background gets it.
			explicit := style.isolate || style.shadow || style.background.A > 0
			if !explicit {
				if b := beautifyPrefs.resolve(scale); b != nil {
					if styled, applyErr := b.apply(img); applyErr == nil {
						img = styled
						project = flatProject(img, scale)
						project.beautified = true
					}
				}
			}
			if project == nil {
				if style.shadow || style.background.A > 0 {
					radius := 0
					if rounded {
						radius = int(16 * scale)
					}
					img, err = buildCanvas([]*image.RGBA{img}, canvasOptions{radius: radius, shadow: style.shadow, background: style.background})
				}
				if err == nil {
					project = flatProject(img, scale)
					if rounded && !style.shadow && style.background.A == 0 {
						project.radius = 16
						img = project.render()
					}
				}
			}
		}
		var copyErr error
		if copyResult && err == nil {
			data, encodeErr := encodePNG(img)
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
			a.finishOutput(&renderJob{skipRegion: true}, img, project, "窗口截图", out)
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
