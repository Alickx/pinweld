package main

import (
	"image"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type quickAccess struct {
	app     *app
	win     *mygo.Window
	img     *image.RGBA
	project *captureProject
	bmp     *ui.Bitmap
	data    imageTransfer
	saving  bool
	status  string
}

func (s *session) quickAndClose() {
	job := s.renderJob()
	if job == nil || s.project != nil || s.replay != nil {
		return
	}
	a, out := s.app, s.app.localOutput()
	s.close()
	go func() {
		img, project := job.output()
		if img != nil {
			mygo.RunOnMain(func() { a.finishOutput(job, img, project, "快捷浮层", out) })
		}
	}()
}

func (a *app) showQuick(img *image.RGBA, project *captureProject) {
	if a.quick != nil && a.quick.win != nil {
		a.quick.win.Close()
	}
	const width, height = 328, 194
	area := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	panel := &quickAccess{app: a, img: img, project: project, bmp: ui.NewBitmap(img)}
	a.quick = panel
	win := mygo.NewWindow(mygo.WindowOptions{Title: "截图快捷浮层", Width: width, Height: height,
		Hidden: true, Frameless: true, Panel: true, AlwaysOnTop: true, DisableResize: true, CornerRadius: 12,
		Content: ui.View(panel.view)})
	panel.win = win
	win.SetBounds(mygo.Rectangle{X: area.X + max(area.Width-width-16, 0), Y: area.Y + max(area.Height-height-16, 0), Width: width, Height: height})
	win.OnClosed(func() {
		panel.win = nil
		if a.quick == panel {
			a.quick = nil
		}
	})
	if !a.capturing && a.sess == nil {
		win.ShowInactive()
	}
	go func() {
		png, err := encodePNG(img)
		data := imageTransfer{png: png}
		if err == nil {
			data.drag = transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, png)))
		}
		win.Update(func() {
			if panel.win != win {
				return
			}
			panel.data = data
			if err != nil {
				panel.status = err.Error()
			}
		})
	}()
}

func (q *quickAccess) view(c *ui.Context) {
	ui.Column(c).Fill().Padding(10).Gap(6).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "截图快捷浮层").Bold().Grow(1)
			ui.Button(c.Key("quick-close"), "关闭").OnClick(func() { q.win.Close() })
		})
		preview := ui.Image(c.Key("quick-image"), q.bmp).Grow(1).FillWidth().Fit(ui.Contain).Label("拖出截图")
		if len(q.data.png) > 0 {
			preview.DragData(q.data.drag).Cursor(ui.CursorGrab)
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Button(c.Key("quick-copy"), "复制").Disabled(len(q.data.png) == 0).OnClick(func() { q.app.copyTransfer(q.data, false) })
			ui.Button(c.Key("quick-save"), "保存…").Disabled(q.saving).OnClick(q.save)
			ui.Button(c.Key("quick-edit"), "标注").OnClick(q.edit)
			ui.Button(c.Key("quick-workbench"), "工作台").OnClick(func() { q.app.openWorkbench(q.img) })
		})
		message := "拖动预览，可把图片送到其他 App"
		if q.status != "" {
			message = q.status
		}
		ui.Text(c, message).FontSize(11).TextColor(c.Theme().TextMuted)
	})
}

func (q *quickAccess) edit() {
	if q.app.capturing || q.app.sess != nil {
		return
	}
	at := mygo.Screen.CursorScreenPoint()
	if pinned := q.app.pinImage(q.img, image.Pt(at.X, at.Y), float64(q.project.scale)); pinned != nil {
		pinned.project = q.project
		pinned.beginAnnotations()
		q.win.Close()
	}
}

func (q *quickAccess) save() {
	win, out, img := q.win, q.app.localOutput(), q.img
	q.saving = true
	go func() {
		path, err := out.write(img, "截图", time.Now(), false, win)
		win.Update(func() {
			if q.win != win {
				return
			}
			q.saving = false
			if err != nil {
				q.status = err.Error()
			} else if path != "" {
				q.status = "已保存"
			}
		})
	}()
}
