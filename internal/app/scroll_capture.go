package app

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
	"pinweld/internal/stitch"
)

type scrollSource func(screen.Options) (*image.RGBA, error)
type scrollStep func(horizontal bool, points int, outlineID uint32) error

type scrollTravel uint8

const (
	scrollReady scrollTravel = iota
	scrollForward
	scrollBack
)

const (
	scrollSettle         = 400 * time.Millisecond
	scrollSettleAttempts = 3
	minScrollStep        = 8
)

type scrollCapture struct {
	app                       *app
	win, outline              *mygo.Window
	selection                 box
	scale                     float64
	source                    scrollSource
	step                      scrollStep
	engine                    *stitch.Builder
	timer                     *time.Timer
	run                       uint64
	mode, unsettled, distance int
	travel                    scrollTravel
	needsPermission           bool
	direction                 int
	running, busy             bool
	limited                   bool
	count                     int
	size                      image.Point
	preview                   *ui.Bitmap
	viewMode                  int
	result                    *image.RGBA
	status                    string
	recorded                  bool
	protected                 []*mygo.Window
}

func liveScrollSource(display screen.Display, region box) scrollSource {
	origin := display.Bounds.Min
	local := region.shifted(-float32(origin.X), -float32(origin.Y))
	localPixels := local.pixels(display.Scale, image.Point{})
	return func(options screen.Options) (*image.RGBA, error) {
		shot, err := screen.CaptureDisplayRegion(display.ID, localPixels, options)
		if err != nil {
			return nil, err
		}
		if shot.Display.Bounds != display.Bounds || shot.Display.Scale != display.Scale {
			return nil, errors.New("显示器位置或倍率已变化，请重新框选")
		}
		return shot.Image, nil
	}
}

// A scroll selection is on one display. Round both edges on its pixel grid
// once so fractional point coordinates never stretch a row or column of text.
func cropScrollFrame(shot screen.Shot, region box) *image.RGBA {
	origin := shot.Display.Bounds.Min
	local := region.shifted(-float32(origin.X), -float32(origin.Y))
	src := local.pixels(shot.Display.Scale, shot.Image.Rect.Min).Intersect(shot.Image.Rect)
	frame := image.NewRGBA(image.Rectangle{Max: src.Size()})
	copyPixels(frame, frame.Rect, shot.Image, src)
	return frame
}

func liveScrollStep(selection box, windows []screen.Window) scrollStep {
	if runtime.GOOS != "darwin" {
		return nil
	}
	point := image.Pt(int(round(selection.X+selection.W/2)), int(round(selection.Y+selection.H/2)))
	target := scrollWindowAt(windows, point, 0)
	return func(horizontal bool, points int, outlineID uint32) error {
		if target.ID == 0 {
			return errors.New("选区内没有可自动滚动的窗口；请框选网页正文，或切换到手动滚动。")
		}
		current, err := screen.Windows()
		if err != nil {
			return err
		}
		front := scrollWindowAt(current, point, outlineID)
		if front.ID != target.ID || front.PID != target.PID || front.Bounds != target.Bounds {
			return errors.New("选区中心已被遮挡，或原窗口已移动。请移开遮挡后继续，或重新框选。")
		}
		if horizontal {
			return screen.ScrollAt(point, points, 0)
		}
		return screen.ScrollAt(point, 0, points)
	}
}

func scrollWindowAt(windows []screen.Window, point image.Point, ignoreID uint32) screen.Window {
	for _, w := range windows {
		if w.ID != ignoreID && w.Alpha > 0 && point.In(w.Bounds) {
			return w
		}
	}
	return screen.Window{}
}

func (a *app) scrollItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "滚动长截图…", Click: func(*mygo.MenuItem, *mygo.Window) {
		if a.scroll != nil {
			a.scroll.win.Focus()
			return
		}
		a.cancelDelay()
		a.freezeIntent(captureIntent{scroll: true})
	}}
}

func (s *session) beginScroll() {
	if !s.hasSel || s.project != nil || s.replay != nil || s.mode != modeIdle || s.app.scroll != nil {
		return
	}
	host := s.anchor()
	if host == nil || host.shot == nil {
		return
	}
	selection, display := s.sel, host.shot.Display
	if selection != selection.intersected(displayBox(display)) || selection.W < 40 || selection.H < 40 {
		s.flash("长截图需要在单个屏幕内框选至少 40 × 40 点")
		return
	}
	if len(s.annots.list) > 0 || s.rounded {
		s.flash("长截图采集原始画面，请先移除标注和圆角，完成后再编辑")
		return
	}
	a := s.app
	source, step := scrollFrameSource(display, selection, s.wins)
	s.close()
	scroll := &scrollCapture{app: a, selection: selection, scale: display.Scale, source: source, step: step}
	if scroll.automatic() {
		scroll.status = "让蓝框覆盖可滚动的网页正文，然后开始自动滚动。"
	} else {
		scroll.status = "开始后，在蓝框内小幅滚动并保留重叠。"
	}
	a.scroll = scroll
	scroll.open(workArea(display))
}

func (sc *scrollCapture) open(area image.Rectangle) {
	region := sc.selection
	frame := image.Rect(int(region.X), int(region.Y), int(round(region.maxX())), int(round(region.maxY())))
	sc.outline = mygo.NewWindow(mygo.WindowOptions{Title: "长截图选区", Hidden: true, Frameless: true, Panel: true,
		Transparent: true, DisableShadow: true, IgnoreMouseEvents: true, DisableResize: true, DisableMove: true,
		Width: frame.Dx(), Height: frame.Dy(), Content: ui.View(func(c *ui.Context) {
			theme := *c.Theme()
			theme.Background = ui.Transparent
			c.SetTheme(&theme)
			ui.Box(c).Fill().Draw(func(painter *ui.Painter, rect ui.Rect) {
				painter.Stroke(ui.Rect{X: rect.X + 1, Y: rect.Y + 1, W: rect.W - 2, H: rect.H - 2}, accent, 0, 2)
			})
		})})
	if runtime.GOOS == "windows" {
		sc.outline.SetContentProtection(true)
	}
	sc.outline.SetContentBounds(mygo.Rectangle{X: frame.Min.X, Y: frame.Min.Y, Width: frame.Dx(), Height: frame.Dy()})
	sc.outline.ShowInactive()
	width, height := min(area.Dx(), 386), min(area.Dy(), 340)
	panel := scrollPanelBounds(area, frame, image.Pt(width, height))
	sc.win = mygo.NewWindow(mygo.WindowOptions{Title: "滚动长截图", Hidden: true, Panel: true, Width: width, Height: height,
		MinWidth: width, MinHeight: height, DisableResize: true, Content: ui.View(sc.view)})
	// On macOS exclude by window ID. Protected windows may not be listed
	// by ScreenCaptureKit, so they cannot be explicitly excluded there.
	if runtime.GOOS == "windows" {
		sc.win.SetContentProtection(true)
	}
	sc.win.SetBounds(mygo.Rectangle{X: panel.Min.X, Y: panel.Min.Y, Width: width, Height: height})
	sc.win.OnClosed(sc.dispose)
	sc.win.ShowInactive()
}

func scrollPanelBounds(area, frame image.Rectangle, size image.Point) image.Rectangle {
	var best image.Rectangle
	least := area.Dx()*area.Dy() + 1
	for _, point := range []image.Point{{X: frame.Max.X + 8, Y: frame.Min.Y}, {X: frame.Min.X - size.X - 8, Y: frame.Min.Y},
		{X: frame.Min.X, Y: frame.Max.Y + 8}, {X: frame.Min.X, Y: frame.Min.Y - size.Y - 8}} {
		point.X = max(area.Min.X, min(point.X, area.Max.X-size.X))
		point.Y = max(area.Min.Y, min(point.Y, area.Max.Y-size.Y))
		bounds := image.Rectangle{Min: point, Max: point.Add(size)}
		intersection := bounds.Intersect(frame)
		if overlap := intersection.Dx() * intersection.Dy(); overlap < least {
			best, least = bounds, overlap
		}
	}
	return best
}

func (sc *scrollCapture) restoreProtectedWindows() {
	for _, w := range sc.protected {
		if w != nil && !w.IsDestroyed() {
			w.SetContentProtection(false)
		}
	}
	sc.protected = nil
}

func (sc *scrollCapture) protectAuxiliaryWindows() {
	if runtime.GOOS != "windows" {
		return
	}
	for _, pinned := range sc.app.pins {
		if pinned.win != nil && pinned.win.IsVisible() && !pinned.win.IsDestroyed() {
			pinned.win.SetContentProtection(true)
			sc.protected = append(sc.protected, pinned.win)
		}
	}
}

func (sc *scrollCapture) stop() {
	sc.running = false
	sc.run++
	if sc.timer != nil {
		sc.timer.Stop()
		sc.timer = nil
	}
	sc.restoreProtectedWindows()
}

func (sc *scrollCapture) dispose() {
	sc.stop()
	if sc.outline != nil {
		sc.outline.Close()
		sc.outline = nil
	}
	sc.win = nil
	sc.engine = nil
	sc.preview = nil
	sc.result = nil
	if sc.app.scroll == sc {
		sc.app.scroll = nil
	}
	sc.app.scheduleMemoryReclaim()
}

func (sc *scrollCapture) automatic() bool { return sc.step != nil && sc.mode == 0 }

func (sc *scrollCapture) toggle() {
	if sc.running {
		sc.stop()
		sc.status = "已暂停。保留当前页面位置即可继续。"
		return
	}
	if sc.busy || sc.limited {
		return
	}
	if sc.engine == nil {
		sc.engine = stitch.New(sc.direction == 1)
		length := sc.selection.H
		if sc.direction == 1 {
			length = sc.selection.W
		}
		sc.distance = max(minScrollStep, int(length)/3)
	}
	sc.running = true
	sc.travel, sc.unsettled, sc.needsPermission = scrollReady, 0, false
	sc.protectAuxiliaryWindows()
	sc.status = "正在采集当前画面，请先不要滚动。"
	sc.schedule(200 * time.Millisecond)
}

func (sc *scrollCapture) reset() {
	if sc.busy || sc.result != nil {
		return
	}
	sc.stop()
	sc.engine, sc.preview, sc.count, sc.size, sc.limited = nil, nil, 0, image.Point{}, false
	sc.status = "已清除预览。请将页面滚回起点，再选择方向后开始。"
}

func (sc *scrollCapture) schedule(delay time.Duration) {
	run := sc.run
	sc.timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if sc.run == run {
				sc.sample()
			}
		})
	})
}

func (sc *scrollCapture) sample() {
	if !sc.running || sc.busy || sc.win == nil || sc.outline == nil {
		return
	}
	sc.timer = nil
	options := screen.Options{HideDesktopIcons: sc.app.hideIcons}
	for _, win := range []*mygo.Window{sc.win, sc.outline} {
		id := screen.WindowID(win.NativeHandle())
		if id == 0 && runtime.GOOS == "darwin" {
			sc.stop()
			sc.status = "无法隐藏滚动长截图窗口，请重新开始。"
			sc.win.Invalidate()
			return
		}
		if id != 0 {
			options.ExcludeWindows = append(options.ExcludeWindows, id)
		}
	}
	for _, pinned := range sc.app.pins {
		if pinned.win != nil && pinned.win.IsVisible() {
			options.ExcludeWindows = append(options.ExcludeWindows, screen.WindowID(pinned.win.NativeHandle()))
		}
	}
	sc.busy = true
	win, source, engine := sc.win, sc.source, sc.engine
	go func() {
		frame, err := source(options)
		var updated bool
		var preview *ui.Bitmap
		if err == nil {
			updated, err = engine.Add(frame)
			if updated {
				preview = ui.NewBitmap(engine.Image(650))
			}
		}
		win.Update(func() {
			if sc.win != win {
				return
			}
			sc.busy = false
			if updated {
				sc.preview, sc.size, sc.count = preview, engine.Size(), engine.Frames()
			}
			if sc.running {
				sc.afterSample(updated, err)
			}
		})
	}()
}

func (sc *scrollCapture) afterSample(updated bool, err error) {
	if errors.Is(err, stitch.ErrLimit) {
		sc.limited = true
	}
	if err != nil && !errors.Is(err, stitch.ErrOverlap) {
		sc.stop()
		sc.status = err.Error()
		return
	}
	if !sc.automatic() {
		if err != nil {
			sc.status = "画面暂时未能对齐。请小幅滚动并保留更多重叠，或完成已拼接部分。"
		} else if updated {
			way := "向下"
			if sc.direction == 1 {
				way = "向右"
			}
			sc.status = "已对齐。将鼠标放在蓝框内，" + way + "缓慢滚动。"
		}
		sc.schedule(scrollSettle)
		return
	}
	if updated || err == nil && sc.travel == scrollReady {
		sc.move(sc.distance, scrollForward)
		return
	}

	// Give animation and lazy rendering time to settle before moving a
	// second time. Only the stitcher can advance the last accepted frame.
	sc.unsettled++
	if sc.unsettled < scrollSettleAttempts {
		sc.schedule(scrollSettle)
		return
	}
	if err == nil {
		switch {
		case sc.travel == scrollBack:
			// The browser settled on the last accepted frame again.
			sc.move(sc.distance, scrollForward)
		case sc.count >= 2:
			sc.finish()
		default:
			sc.stop()
			sc.status = "页面没有继续滚动。请确认选区中心在可滚动内容内，且页面未到末尾。"
		}
		return
	}
	if sc.travel == scrollForward && sc.distance > minScrollStep {
		// A browser can clamp or amplify the requested wheel delta. Recover
		// some overlap instead of assuming that reversing the full delta
		// will land on exactly the last accepted frame.
		sc.distance = max(minScrollStep, sc.distance/2)
		sc.move(-sc.distance, scrollBack)
		return
	}
	sc.stop()
	if sc.count >= 2 {
		sc.status = "仍找不到可靠的重叠，已暂停。可完成已拼接部分，或重新框选正文。"
	} else {
		sc.status = "找不到可靠的重叠。请重新框选正文，避开浮窗或视频，再从起点开始。"
	}
}

func (sc *scrollCapture) move(points int, travel scrollTravel) {
	if err := sc.step(sc.direction == 1, points, screen.WindowID(sc.outline.NativeHandle())); err != nil {
		sc.stop()
		sc.needsPermission = errors.Is(err, screen.ErrScrollPermission)
		sc.status = err.Error()
		return
	}
	if travel == scrollBack {
		sc.status = "正在回退一小步，重新寻找重叠。"
	} else {
		sc.status = "正在自动滚动；可暂停或提前完成。"
	}
	sc.travel, sc.unsettled = travel, 0
	sc.schedule(scrollSettle)
}

func (sc *scrollCapture) finish() {
	if sc.busy || sc.count < 2 || sc.result != nil {
		return
	}
	sc.stop()
	sc.busy = true
	sc.status = "正在生成原分辨率长图…"
	sc.outline.Close()
	sc.outline = nil
	win, engine := sc.win, sc.engine
	go func() {
		img := engine.Image(0)
		bitmap := ui.NewBitmap(img)
		win.Update(func() {
			if sc.win == win {
				sc.result, sc.preview, sc.busy, sc.engine = img, bitmap, false, nil
				win.SetResizable(true)
				sc.status = "长图已生成，选择一种输出方式。"
			}
		})
	}()
}

func (sc *scrollCapture) output(action string) {
	if sc.result == nil || sc.busy {
		return
	}
	win, img, out := sc.win, sc.result, sc.app.localOutput()
	if action == "贴图" {
		at := image.Pt(int(round(sc.selection.X)), int(round(sc.selection.Y)))
		if sc.app.pinLongImage(img, at, flatProject(img, sc.scale)) != nil {
			sc.outputDone(action, out, nil)
		} else {
			sc.status = "无法创建贴图：已达贴图工作区容量上限。"
		}
		return
	}
	sc.busy = true
	go func() {
		var err error
		var path string
		var encodedPNG []byte
		if action == "保存" {
			path, encodedPNG, err = out.writeWithPNG(img, nil, "长截图", time.Now(), false, win)
		} else {
			var data []byte
			if data, err = encodePNGFast(img); err == nil {
				err = mygo.Clipboard.WriteImage(data)
				if err == nil {
					mygo.Clipboard.Flush()
				}
			}
		}
		win.Update(func() {
			if sc.win != win {
				return
			}
			sc.busy = false
			if err != nil {
				sc.status = action + "失败：" + err.Error()
			} else if action != "保存" || path != "" {
				sc.outputDone(action, out, encodedPNG)
			}
		})
	}()
}

func (sc *scrollCapture) outputDone(action string, out localOutput, encodedPNG []byte) {
	sc.status = "已" + action + "长截图"
	if sc.recorded {
		return
	}
	sc.recorded = true
	sc.app.recordRegion(sc.selection)
	sc.app.rememberProjectEncoded(sc.result, encodedPNG, flatProject(sc.result, sc.scale), "长截图")
	if out.auto && action != "保存" {
		img, app := sc.result, sc.app
		app.historyJobs.Add(1)
		go func() {
			defer app.historyJobs.Done()
			if _, _, err := out.writeWithPNG(img, encodedPNG, "长截图", time.Now(), true, nil); err != nil {
				app.notify("长截图自动保存失败", err.Error())
			}
		}()
	}
}

func (sc *scrollCapture) view(c *ui.Context) {
	ui.Column(c).Fill().Padding(12).Gap(8).Children(func() {
		if sc.result == nil {
			ui.Segmented(c.Key("scroll-axis"), &sc.direction, "纵向 ↓", "横向 →").Disabled(sc.engine != nil)
			if sc.step != nil {
				ui.Segmented(c.Key("scroll-mode"), &sc.mode, "自动滚动", "手动滚动").Disabled(sc.running || sc.busy || sc.limited)
			}
		}
		ui.Box(c).Grow(1).FillWidth().Background(c.Theme().Surface).Radius(8).Children(func() {
			if sc.result != nil {
				longImageView(c, sc.preview, sc.scale, &sc.viewMode)
			} else if sc.preview != nil {
				ui.Image(c, sc.preview).Fill().Fit(ui.Contain).Label("拼接预览")
			}
		})
		if sc.count > 0 {
			ui.Text(c, fmt.Sprintf("%d 段 · %d × %d px", sc.count, sc.size.X, sc.size.Y)).Bold()
		}
		ui.Text(c, sc.status).FontSize(12).TextColor(c.Theme().TextMuted)
		if sc.needsPermission && sc.automatic() {
			ui.Button(c.Key("scroll-permission"), "打开辅助功能设置…").OnClick(askAccessibility)
		}
		ui.Row(c).Gap(6).Children(func() {
			if sc.result != nil {
				ui.PrimaryButton(c.Key("scroll-copy"), "复制").Disabled(sc.busy).OnClick(func() { sc.output("复制") })
				ui.Button(c.Key("scroll-save"), "保存…").Disabled(sc.busy).OnClick(func() { sc.output("保存") })
				ui.Button(c.Key("scroll-pin"), "贴图").Disabled(sc.busy).OnClick(func() { sc.output("贴图") })
				ui.Button(c.Key("scroll-understand"), "内容理解").OnClick(func() { sc.app.openUnderstanding(sc.result, nil) })
			} else {
				label := "开始采集"
				if sc.automatic() {
					label = "开始自动滚动"
				}
				if sc.running {
					label = "暂停"
				} else if sc.count > 0 {
					label = "继续采集"
				}
				ui.Button(c.Key("scroll-toggle"), label).Disabled(sc.limited || sc.busy && !sc.running).OnClick(sc.toggle)
				ui.PrimaryButton(c.Key("scroll-finish"), "完成长图").Disabled(sc.count < 2 || sc.busy).OnClick(sc.finish)
				ui.Button(c.Key("scroll-reset"), "重置").Disabled(sc.engine == nil || sc.busy).OnClick(sc.reset)
			}
			ui.Button(c.Key("scroll-close"), "关闭").OnClick(func() { sc.win.Close() })
		})
		sc.app.keys().onShortcut(c, "dismiss-utility", func() { sc.win.Close() })
		sc.app.bindWindowMenuShortcuts(c)
	})
}

func longImageView(c *ui.Context, bitmap *ui.Bitmap, captureScale float64, mode *int) {
	ui.Column(c).Absolute().Fill().Gap(4).Children(func() {
		ui.Segmented(c.Key("long-image-mode"), mode, "原始大小", "全图")
		if *mode == 1 {
			ui.Image(c, bitmap).Grow(1).MinHeight(0).FillWidth().Fit(ui.Contain).Label("长截图全图")
			return
		}
		ui.ScrollBoth(c.Key("long-image-scroll")).Grow(1).MinHeight(0).FillWidth().Children(func() {
			width, height := ui.ImageSize(bitmap)
			scale := float32(captureScale)
			if scale <= 0 {
				scale = 1
			}
			ui.Image(c, bitmap).Size(width/scale, height/scale).Shrink(0).Fit(ui.FillBox).Label("长截图原图")
		})
	})
}
