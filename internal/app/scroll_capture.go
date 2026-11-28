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

type scrollCapture struct {
	app           *app
	win, outline  *mygo.Window
	selection     box
	scale         float64
	source        scrollSource
	engine        *stitch.Builder
	timer         *time.Timer
	direction     int
	running, busy bool
	limited       bool
	count         int
	size          image.Point
	preview       *ui.Bitmap
	result        *image.RGBA
	status        string
	recorded      bool
	protected     []*mygo.Window
}

func liveScrollSource(display screen.Display, region box) scrollSource {
	return func(options screen.Options) (*image.RGBA, error) {
		shot, err := screen.CaptureDisplay(display.ID, options)
		if err != nil {
			return nil, err
		}
		if shot.Display.Bounds != display.Bounds || shot.Display.Scale != display.Scale {
			return nil, errors.New("显示器位置或倍率已变化，请重新框选")
		}
		return compose(region, display.Scale, []screen.Shot{shot}), nil
	}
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
	s.close()
	scroll := &scrollCapture{app: a, selection: selection, scale: display.Scale,
		source: scrollFrameSource(display, selection), status: "选择方向并开始；在蓝框内慢慢滚动，每步保留至少约 1/3 重叠。"}
	a.scroll = scroll
	scroll.open(workArea(display))
}

func (sc *scrollCapture) open(area image.Rectangle) {
	region := sc.selection
	frame := image.Rect(int(region.X), int(region.Y), int(round(region.maxX())), int(round(region.maxY())))
	sc.outline = mygo.NewWindow(mygo.WindowOptions{Title: "长截图选区", Hidden: true, Frameless: true, Panel: true,
		Transparent: true, DisableShadow: true, IgnoreMouseEvents: true, DisableResize: true, DisableMove: true,
		Width: frame.Dx(), Height: frame.Dy(), Content: ui.View(func(c *ui.Context) {
			ui.Box(c).Fill().Draw(func(painter *ui.Painter, rect ui.Rect) {
				painter.Stroke(ui.Rect{X: rect.X + 1, Y: rect.Y + 1, W: rect.W - 2, H: rect.H - 2}, accent, 0, 2)
			})
		})})
	sc.outline.SetContentProtection(true)
	sc.outline.SetContentBounds(mygo.Rectangle{X: frame.Min.X, Y: frame.Min.Y, Width: frame.Dx(), Height: frame.Dy()})
	sc.outline.ShowInactive()
	width, height := min(area.Dx(), 386), min(area.Dy(), 400)
	panel := scrollPanelBounds(area, frame, image.Pt(width, height))
	sc.win = mygo.NewWindow(mygo.WindowOptions{Title: "滚动长截图", Hidden: true, Panel: true, Width: width, Height: height,
		DisableResize: true, Content: ui.View(sc.view)})
	sc.win.SetContentProtection(true)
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
	if quick := sc.app.quick; quick != nil && quick.win != nil && !quick.win.IsDestroyed() {
		quick.win.SetContentProtection(true)
		sc.protected = append(sc.protected, quick.win)
	}
}

func (sc *scrollCapture) stop() {
	sc.running = false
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
	if sc.app.scroll == sc {
		sc.app.scroll = nil
	}
}

func (sc *scrollCapture) toggle() {
	if sc.running {
		sc.stop()
		sc.status = "已暂停；恢复前不要滚离上一段。"
		return
	}
	if sc.busy || sc.limited {
		return
	}
	if sc.engine == nil {
		sc.engine = stitch.New(sc.direction == 1)
	}
	sc.running = true
	sc.protectAuxiliaryWindows()
	sc.status = "等待画面；先不要滚动，看到第一段后再开始。"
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
	sc.timer = time.AfterFunc(delay, func() { mygo.RunOnMain(sc.sample) })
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
	if quick := sc.app.quick; quick != nil && quick.win != nil {
		options.ExcludeWindows = append(options.ExcludeWindows, screen.WindowID(quick.win.NativeHandle()))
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
				if sc.running {
					way := "向下"
					if sc.direction == 1 {
						way = "向右"
					}
					sc.status = "已对齐。将鼠标放在蓝框内，继续" + way + "慢滚。"
				}
			}
			if errors.Is(err, stitch.ErrLimit) {
				sc.stop()
				sc.limited = true
			} else if err != nil && !errors.Is(err, stitch.ErrOverlap) {
				sc.stop()
			}
			if err != nil {
				sc.status = err.Error()
			}
			if sc.running {
				sc.schedule(420 * time.Millisecond)
			}
		})
	}()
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
		win.Update(func() {
			if sc.win == win {
				sc.result, sc.busy, sc.engine = img, false, nil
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
			sc.outputDone(action, out)
		} else {
			sc.status = "无法创建贴图：已达贴图工作区容量上限。"
		}
		return
	}
	sc.busy = true
	go func() {
		var err error
		var path string
		if action == "保存" {
			path, err = out.write(img, "长截图", time.Now(), false, win)
		} else {
			var data []byte
			if data, err = encodePNG(img); err == nil {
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
				sc.outputDone(action, out)
			}
		})
	}()
}

func (sc *scrollCapture) outputDone(action string, out localOutput) {
	sc.status = "已" + action + "长截图"
	if sc.recorded {
		return
	}
	sc.recorded = true
	sc.app.recordRegion(sc.selection)
	sc.app.rememberProject(sc.result, flatProject(sc.result, sc.scale), "长截图")
	if out.auto && action != "保存" {
		img, app := sc.result, sc.app
		app.historyJobs.Add(1)
		go func() {
			defer app.historyJobs.Done()
			if _, err := out.write(img, "长截图", time.Now(), true, nil); err != nil {
				app.notify("长截图自动保存失败", err.Error())
			}
		}()
	}
}

func (sc *scrollCapture) view(c *ui.Context) {
	ui.Column(c).Fill().Padding(12).Gap(8).Children(func() {
		if sc.result == nil {
			ui.Segmented(c.Key("scroll-axis"), &sc.direction, "纵向 ↓", "横向 →").Disabled(sc.engine != nil)
		}
		ui.Box(c).Grow(1).FillWidth().Background(c.Theme().Surface).Radius(8).Draw(func(p *ui.Painter, rect ui.Rect) {
			if sc.preview != nil {
				p.Image(sc.preview, fitOCRPreview(box{X: rect.X, Y: rect.Y, W: rect.W, H: rect.H}, sc.size.X, sc.size.Y).rect(), ui.FillBox)
			}
		})
		if sc.count > 0 {
			ui.Text(c, fmt.Sprintf("%d 段 · %d × %d px", sc.count, sc.size.X, sc.size.Y)).Bold()
		}
		ui.Text(c, sc.status).FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Row(c).Gap(6).Children(func() {
			if sc.result != nil {
				ui.PrimaryButton(c.Key("scroll-copy"), "复制").Disabled(sc.busy).OnClick(func() { sc.output("复制") })
				ui.Button(c.Key("scroll-save"), "保存…").Disabled(sc.busy).OnClick(func() { sc.output("保存") })
				ui.Button(c.Key("scroll-pin"), "贴图").Disabled(sc.busy).OnClick(func() { sc.output("贴图") })
				ui.Button(c.Key("scroll-understand"), "内容理解").OnClick(func() { sc.app.openUnderstanding(sc.result, nil) })
			} else {
				label := "开始滚动"
				if sc.running {
					label = "暂停"
				} else if sc.count > 0 {
					label = "继续滚动"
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
