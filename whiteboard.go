package main

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type whiteboardForm struct {
	win                   *mygo.Window
	width, height, status string
	transparent, building bool
}

func (a *app) whiteboardItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "新建白板…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openWhiteboardForm() }}
}

func (a *app) openWhiteboardForm() {
	if a.sess != nil || a.capturing {
		return
	}
	a.cancelDelay()
	if a.board != nil {
		a.board.win.Focus()
		return
	}
	form := &whiteboardForm{width: "1280", height: "720"}
	a.board = form
	form.win = mygo.NewWindow(mygo.WindowOptions{Title: "新建白板", Width: 410, Height: 236, DisableResize: true,
		Content: ui.View(func(c *ui.Context) { form.view(c, a) })})
	form.win.OnClosed(func() { a.board = nil })
}

func (f *whiteboardForm) view(c *ui.Context, a *app) {
	ui.Column(c).Fill().Padding(18).Gap(10).Children(func() {
		ui.Text(c, "画布尺寸（像素）").Bold()
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c.Key("board-width"), &f.width).Label("宽度").Grow(1)
			ui.Text(c, "×")
			ui.TextInput(c.Key("board-height"), &f.height).Label("高度").Grow(1)
		})
		ui.Checkbox(c.Key("board-transparent"), &f.transparent, "透明背景（PNG / TIFF 保留透明度）")
		ui.Text(c, f.status).FontSize(12).TextColor(c.Theme().TextMuted)
		ui.Row(c).Gap(8).Children(func() {
			ui.PrimaryButton(c.Key("board-create"), "创建白板").Disabled(f.building).OnClick(func() { a.createWhiteboard(f) })
			ui.Button(c.Key("board-cancel"), "取消").OnClick(f.win.Close)
		})
	})
}

func (a *app) createWhiteboard(f *whiteboardForm) {
	width, okW := positiveSize(f.width)
	height, okH := positiveSize(f.height)
	if !okW || !okH || width*height > 16_000_000 {
		f.status = "每边须为 1–16384，且总面积不超过 1600 万像素。"
		return
	}
	if a.sess != nil || a.capturing {
		f.status = "请先结束当前截图。"
		return
	}
	f.building = true
	win, transparent := f.win, f.transparent
	go func() {
		project := blankProject(width, height, transparent)
		win.Update(func() {
			if a.board != f {
				return
			}
			f.building = false
			if a.sess != nil || a.capturing {
				f.status = "请先结束当前截图。"
				return
			}
			win.Close()
			a.openWhiteboard(project, transparent)
		})
	}()
}

func blankProject(width, height int, transparent bool) *captureProject {
	base := image.NewRGBA(image.Rect(0, 0, width, height))
	if !transparent {
		draw.Draw(base, base.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	}
	return flatProject(base, 1)
}

func (a *app) openWhiteboard(project *captureProject, transparent bool) {
	area := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	width, height := min(960, area.Width-32), min(700, area.Height-48)
	if width < 320 || height < 280 {
		a.notify("无法打开白板", "当前屏幕没有足够的编辑空间。")
		return
	}
	s := &session{app: a, project: project, whiteboard: true, boardAlpha: transparent}
	s.editor = a.newEditor()
	s.sel, s.hasSel = project.size, true
	s.useTool(toolPen)
	o := newOverlay(s, project.shot(), image.Rect(0, 0, width, height))
	o.ready = true
	s.overlays, s.active, a.sess = []*overlay{o}, o, s
	win := mygo.NewWindow(mygo.WindowOptions{Title: "白板 · " + itoa(project.base.Rect.Dx()) + " × " + itoa(project.base.Rect.Dy()) + " px",
		Width: width, Height: height, MinWidth: 320, MinHeight: 280, Content: ui.View(func(c *ui.Context) {
			o.projectSize()
			o.view(c)
		})})
	o.win = win
	win.OnClosed(func() {
		o.win = nil
		if a.sess == s {
			s.close()
		}
	})
}

func paintBoardGrid(painter *ui.Painter, area box) {
	const cell = 12
	painter.Fill(area.rect(), ui.RGB(237, 239, 243), 0)
	for row, top := 0, area.Y; top < area.maxY(); row, top = row+1, top+cell {
		for left := area.X + float32(row%2)*cell; left < area.maxX(); left += 2 * cell {
			painter.Fill(box{X: left, Y: top, W: min(cell, area.maxX()-left), H: min(cell, area.maxY()-top)}.rect(), ui.RGB(203, 208, 217), 0)
		}
	}
}
