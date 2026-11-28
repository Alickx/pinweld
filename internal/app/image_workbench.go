package app

import (
	"fmt"
	"image"
	"image/color"
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/platform"
)

const workbenchLimit = 24

type imageWorkbench struct {
	app                         *app
	win                         *mygo.Window
	images                      []*image.RGBA
	img, wallpaper              *image.RGBA
	bmp                         *ui.Bitmap
	data                        imageTransfer
	padding, radius             float64
	ratio, layout, background   string
	shadow, balance             bool
	version                     uint64
	building, importing, saving bool
	status                      string
}

func (a *app) openWorkbench(img *image.RGBA) {
	w := a.workbench
	if w == nil || w.win == nil {
		w = &imageWorkbench{app: a, padding: 32, radius: 12, ratio: "原比例", layout: "纵向", background: "#E4ECFC", shadow: true, balance: true}
		a.workbench = w
		w.win = mygo.NewWindow(mygo.WindowOptions{Title: "图片工作台", Width: 920, Height: 620, MinWidth: 800, MinHeight: 520, Content: ui.View(w.view)})
		w.win.OnClosed(func() {
			w.win = nil
			if a.workbench == w {
				a.workbench = nil
			}
		})
	} else {
		w.win.Show()
		w.win.Focus()
	}
	if img != nil {
		if len(w.images) >= workbenchLimit || w.pixelBudget() < img.Rect.Dx()*img.Rect.Dy() || w.importing {
			w.status = "无法加入图片：已达容量上限或正在导入"
			w.win.Invalidate()
			return
		}
		w.images = append(w.images, img)
		w.refresh()
	}
}

func (w *imageWorkbench) pixelBudget() int {
	remaining := imagePixelLimit
	for _, img := range w.images {
		remaining -= img.Rect.Dx() * img.Rect.Dy()
	}
	return remaining
}

func (w *imageWorkbench) refresh() {
	w.version++
	w.data = imageTransfer{}
	w.rebuild()
}

func (w *imageWorkbench) rebuild() {
	if w.win == nil || w.building {
		return
	}
	if len(w.images) == 0 {
		w.bmp, w.img = nil, nil
		w.win.Invalidate()
		return
	}
	bg, ok := parseHexColor(w.background)
	if !ok && w.background != "" {
		w.status = "请输入有效的 HEX 颜色，留空则为透明"
		w.win.Invalidate()
		return
	}
	ratios := map[string]image.Point{"1:1": {X: 1, Y: 1}, "16:9": {X: 16, Y: 9}, "4:3": {X: 4, Y: 3}, "9:16": {X: 9, Y: 16}}
	opts := canvasOptions{padding: int(w.padding), radius: int(w.radius), ratio: ratios[w.ratio], shadow: w.shadow,
		balance: w.balance, horizontal: w.layout == "横向", wallpaper: w.wallpaper, background: color.NRGBA{R: bg.R, G: bg.G, B: bg.B, A: bg.A}}
	images, version, win := slices.Clone(w.images), w.version, w.win
	w.building = true
	w.status = "正在生成预览…"
	win.Invalidate()
	go func() {
		img, err := buildCanvas(images, opts)
		var bitmap *ui.Bitmap
		if err == nil {
			bitmap = ui.NewBitmap(img)
		}
		win.Update(func() {
			if w.win != win {
				return
			}
			w.building = false
			if w.version != version {
				w.rebuild()
				return
			}
			w.img, w.bmp = img, bitmap
			if err != nil {
				w.status = err.Error()
			} else {
				w.status = fmt.Sprintf("%d × %d px", img.Rect.Dx(), img.Rect.Dy())
			}
		})
	}()
}

func (w *imageWorkbench) importData(load func() ([]*image.RGBA, error), wallpaper bool) {
	if w.importing || w.win == nil {
		return
	}
	w.importing = true
	win := w.win
	go func() {
		images, err := load()
		win.Update(func() {
			if w.win != win {
				return
			}
			w.importing = false
			if err != nil {
				w.status = "导入失败：" + err.Error()
				return
			}
			if len(images) == 0 {
				return
			}
			if wallpaper {
				w.wallpaper = images[0]
			} else {
				w.images = append(w.images, images...)
			}
			w.refresh()
		})
	}()
}

func (w *imageWorkbench) chooseFiles(wallpaper bool) {
	limit, pixels := workbenchLimit-len(w.images), w.pixelBudget()
	if wallpaper {
		limit, pixels = 1, 20_000_000
	}
	win := w.win
	w.importData(func() ([]*image.RGBA, error) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "选择本地图片", Multiple: !wallpaper, Filters: imageExtensions})
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		items, err := transfer.FileData(paths...)
		if err != nil {
			return nil, err
		}
		return readImageDrop(items, limit, pixels)
	}, wallpaper)
}

func (w *imageWorkbench) drop(data transfer.Data) {
	limit, pixels := workbenchLimit-len(w.images), w.pixelBudget()
	w.importData(func() ([]*image.RGBA, error) { return readImageDrop(data, limit, pixels) }, false)
}

func (w *imageWorkbench) export(action string) {
	if w.img == nil || w.building || w.saving || w.win == nil {
		return
	}
	win, img, out := w.win, w.img, w.app.localOutput()
	version, data := w.version, w.data
	w.saving = true
	go func() {
		var err error
		var path string
		switch {
		case action == "save":
			path, err = out.write(img, "工作台图片", time.Now(), false, win)
		case action == "copy" && len(data.png) == 0:
			data.png, err = encodePNG(img)
		case action != "copy" && data.path == "":
			data, err = prepareImageTransfer(img)
		}
		win.Update(func() {
			if w.win != win {
				return
			}
			w.saving = false
			if w.version != version {
				return
			}
			if err != nil {
				w.status = err.Error()
				return
			}
			w.data = data
			switch action {
			case "save":
				if path != "" {
					w.status = "已保存：" + path
				}
			case "copy":
				if w.app.copyTransfer(data, false) {
					w.status = "已复制图片"
				}
			case "file":
				if w.app.copyTransfer(data, true) {
					w.status = "已复制文件，可粘贴到" + fileManagerLabel()
				}
			case "share":
				w.app.shareTransfer(data)
			case "drag":
				w.status = "可将预览拖出为文件"
			}
		})
	}()
}

func (w *imageWorkbench) view(c *ui.Context) {
	ready := w.img != nil && !w.building && !w.saving && (w.background == "" || validCanvasColor(w.background))
	ui.Column(c).Fill().Padding(16).Gap(10).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("图片工作台  ·  %d 张", len(w.images))).Bold().Grow(1)
			ui.Button(c.Key("workbench-add"), "添加本地图片…").Disabled(w.importing || len(w.images) >= workbenchLimit).OnClick(func() { w.chooseFiles(false) })
			ui.Button(c.Key("workbench-remove"), "移除最后一张").Disabled(w.importing || len(w.images) == 0).OnClick(func() {
				w.images = slices.Delete(w.images, len(w.images)-1, len(w.images))
				w.refresh()
			})
			ui.Button(c.Key("workbench-clear"), "清空").Disabled(w.importing || len(w.images) == 0).OnClick(func() { w.images = nil; w.refresh() })
		})
		ui.Row(c).Grow(1).Gap(14).Children(func() {
			preview := ui.Box(c.Key("workbench-preview")).Grow(1).FillHeight().Background(c.Theme().Surface).Radius(8)
			if !w.importing {
				if drop, ok := ui.DropData(preview, imageDrop); ok {
					w.drop(drop.Data)
				}
			}
			preview.Children(func() {
				if w.bmp == nil {
					ui.Column(c).Fill().Center().Children(func() { ui.Text(c, "拖入本地图片，按导入顺序合并").TextColor(c.Theme().TextMuted) })
				} else {
					picture := ui.Image(c.Key("workbench-output"), w.bmp).Fill().Padding(10).Fit(ui.Contain).Label("合并图片预览")
					if ready && w.data.path != "" {
						picture.DragData(w.data.drag).Cursor(ui.CursorGrab)
					}
				}
			})
			ui.Column(c).Width(220).Gap(8).Children(func() {
				ui.Text(c, "拼接方向 / 输出比例").Bold()
				ui.Select(c.Key("workbench-layout"), &w.layout, []string{"纵向", "横向"}).OnChange(w.refresh)
				ui.Select(c.Key("workbench-ratio"), &w.ratio, []string{"原比例", "1:1", "16:9", "4:3", "9:16"}).OnChange(w.refresh)
				ui.Text(c, fmt.Sprintf("留白  %d px", int(w.padding)))
				ui.StepSlider(c.Key("workbench-padding"), &w.padding, 0, 200, 2).Label("留白").OnChange(w.refresh)
				ui.Text(c, fmt.Sprintf("圆角  %d px", int(w.radius)))
				ui.StepSlider(c.Key("workbench-radius"), &w.radius, 0, 80, 1).Label("圆角").OnChange(w.refresh)
				ui.Checkbox(c.Key("workbench-shadow"), &w.shadow, "阴影").OnChange(w.refresh)
				ui.Checkbox(c.Key("workbench-balance"), &w.balance, "自动平衡").OnChange(w.refresh)
				ui.TextInput(c.Key("workbench-background"), &w.background).Label("背景色").Placeholder("HEX 色值，空白为透明").OnChange(w.refresh)
				ui.Row(c).Gap(6).Children(func() {
					ui.Button(c.Key("workbench-wallpaper"), "背景图…").Disabled(w.importing).OnClick(func() { w.chooseFiles(true) })
					ui.Button(c.Key("workbench-wallpaper-clear"), "移除背景图").Disabled(w.wallpaper == nil || w.importing).OnClick(func() { w.wallpaper = nil; w.refresh() })
				})
			})
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.PrimaryButton(c.Key("workbench-save"), "保存…").Disabled(!ready).OnClick(func() { w.export("save") })
			if platform.PrintSupported() {
				ui.Button(c.Key("workbench-print"), "打印…").Disabled(!ready).OnClick(func() { w.app.printImage(w.img) })
			}
			ui.Button(c.Key("workbench-copy"), "复制图片").Disabled(!ready).OnClick(func() { w.export("copy") })
			ui.Button(c.Key("workbench-file"), "复制文件").Disabled(!ready).OnClick(func() { w.export("file") })
			ui.Button(c.Key("workbench-drag"), "拖出图片").Disabled(!ready).OnClick(func() { w.export("drag") })
			if platform.ShareSupported() {
				ui.Button(c.Key("workbench-share"), "AirDrop…").Disabled(!ready).OnClick(func() { w.export("share") })
			}
			ui.Button(c.Key("workbench-understand"), "内容理解").Disabled(!ready).OnClick(func() { w.app.openUnderstanding(w.img, nil) })
		})
		ui.Text(c, w.status).FontSize(12).TextColor(c.Theme().TextMuted)
		w.app.bindWindowMenuShortcuts(c)
	})
}

func fileManagerLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "访达"
	case "windows":
		return "资源管理器"
	default:
		return "文件管理器"
	}
}

func validCanvasColor(value string) bool {
	_, ok := parseHexColor(value)
	return ok
}
