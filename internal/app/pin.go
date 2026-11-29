package app

import (
	"crypto/rand"
	"fmt"
	"image"
	"math"
	"runtime"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/ocr"
	"pinweld/internal/platform"
)

// pin is a picture pinned to the screen: a window of its own, over every
// other, that the user can move, zoom and copy from.
type pin struct {
	app                      *app
	win                      *mygo.Window
	img                      *image.RGBA
	bmp                      *ui.Bitmap
	zoom                     float32
	id, asset, group         string
	at                       image.Point
	hidden, onTop, transient bool
	// opacity is how see-through the picture shows, 1 for solid.
	opacity                 float64
	hover                   bool
	noHighlight             bool
	source                  *image.RGBA
	text                    string
	gray, inverted, editing bool
	crop                    *pinCrop
	passthrough             bool
	project                 *captureProject
	editor                  *overlay
	savedBounds             mygo.Rectangle
	recognition             *pinRecognition
}

// pinImage shows img on the screen at the point at, in screen coordinates,
// with the picture's scale: one point of the screen is one pixel of img
// divided by scale.
func (a *app) pinImage(img *image.RGBA, at image.Point, scale float64, project *captureProject, text string) *pin {
	return a.pinImageAtZoom(img, at, scale, 1, project, text)
}

const minPinZoom = 0.025

func (a *app) pinLongImage(img *image.RGBA, at image.Point, project *captureProject) *pin {
	display := mygo.Screen.DisplayNearestPoint(mygo.Point{X: at.X, Y: at.Y})
	scale, area := max(display.ScaleFactor, 1), display.WorkArea
	size := img.Bounds().Size()
	zoom := max(minPinZoom, min(1, float64(max(area.Width-36, 1))*scale/float64(size.X), float64(max(area.Height-36, 1))*scale/float64(size.Y)))
	at.X = max(area.X, min(at.X, area.X+area.Width-int(math.Round(float64(size.X)*zoom/scale))))
	at.Y = max(area.Y, min(at.Y, area.Y+area.Height-int(math.Round(float64(size.Y)*zoom/scale))))
	return a.pinImageAtZoom(img, at, scale, float32(zoom), project, "")
}

func (a *app) pinImageAtZoom(img *image.RGBA, at image.Point, scale float64, zoom float32, project *captureProject, text string) *pin {
	if img == nil || img.Bounds().Empty() || !a.canAddPin(img) {
		return nil
	}
	record := pinRecord{ID: rand.Text(), Asset: rand.Text(), Group: a.pinSpace.active, X: at.X, Y: at.Y,
		Zoom: zoom, Opacity: 1, OnTop: true, Text: text}
	p := a.newPin(record, img, img, project)
	p.openWindow(scale, false)
	if !a.capturing {
		p.win.Show()
	}
	a.pinsChanged()
	return p
}

func (p *pin) openWindow(scale float64, restore bool) {
	p.bmp = ui.NewBitmap(p.img)
	w, h := p.sizePts(scale)
	if restore {
		p.at = restorePinPosition(p.at, image.Pt(w, h))
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:             "贴图",
		Frameless:         true,
		CornerRadius:      16,
		Panel:             true,
		AlwaysOnTop:       p.onTop,
		Hidden:            true,
		Width:             w,
		Height:            h,
		Content:           ui.View(p.view),
		DisableFullScreen: true,
		DisableResize:     true,
	})
	p.win = win
	win.SetBounds(mygo.Rectangle{X: p.at.X, Y: p.at.Y, Width: w, Height: h})
	win.SetOpacity(p.opacity)
	win.SetIgnoreMouseEvents(p.passthrough)
	win.OnMove(func() {
		if p.editor != nil || p.win != win {
			return
		}
		bounds := win.Bounds()
		if at := image.Pt(bounds.X, bounds.Y); at != p.at {
			p.at = at
			p.app.pinsChanged()
		}
	})
	win.OnClosed(func() {
		if p.editor != nil {
			s := p.editor.sess
			s.clearAllNumeric()
			p.app.rememberColors(s.colors)
			p.editor.win = nil
			p.editor = nil
		}
		p.recognition = nil
		p.win = nil
		p.bmp = nil
		if !p.app.pinSpace.quitting {
			p.app.forgetPin(p)
		}
	})
}

// sizePts returns the window's size in points, at its zoom.
func (p *pin) sizePts(scale float64) (w, h int) {
	if scale <= 0 {
		scale = 1
	}
	b := p.img.Bounds()
	return max(int(math.Round(float64(b.Dx())/scale*float64(p.zoom))), 1),
		max(int(math.Round(float64(b.Dy())/scale*float64(p.zoom))), 1)
}

// view builds the picture, which the window shows whole.
func (p *pin) view(c *ui.Context) {
	if p.editor != nil {
		p.editor.projectSize()
		p.editor.view(c)
		return
	}
	if p.recognition != nil && p.recognition.ready {
		p.recognitionView(c)
		return
	}
	radius := float32(0)
	if p.win != nil {
		radius = float32(p.win.CornerRadius())
	}
	cursor := ui.CursorMove
	if p.crop != nil {
		cursor = ui.CursorCrosshair
	}
	root := ui.Box(c).Fill().Cursor(cursor).
		ContextMenu(p.menu).
		HandleInput(p.input).
		Focusable().AutoFocus().
		Draw(func(paint *ui.Painter, r ui.Rect) {
			p.paint(paint, r, radius)
		})
	if p.crop == nil {
		if drop, ok := ui.DropData(root, imageDrop); ok {
			p.app.openWorkbench(p.img)
			p.app.workbench.drop(drop.Data)
		}
		root.Children(func() {
			if ui.Box(c.Key("drag")).Fill().DragWindow().WindowDoubleClicked() {
				p.close()
			}
		})
	}
	p.hover = root.Hovered()
}

func (p *pin) paint(paint *ui.Painter, rect ui.Rect, radius float32) {
	paint.Image(p.bmp, rect, ui.FillBox)
	if p.hover && !p.noHighlight && !p.passthrough {
		paint.Stroke(rect, ui.RGBA(10, 132, 255, 0.85), radius, 2)
	}
	if p.crop != nil {
		keys := p.app.keys()
		paintPinCrop(paint, rect, p.crop, "拖选 · "+keys.keyHint("apply-crop")+" 裁剪 · "+keys.keyHint("pin-close")+" 取消")
	}
	if p.recognition != nil {
		paint.Fill(ui.Rect{W: min(rect.W, 152), H: 23}, ui.RGBA(0, 0, 0, .75), 3)
		paint.Text(6, 3, "正在识别…", 12, ui.RGB(255, 255, 255))
	}
}

// input handles the wheel, the keys and the presses of a pin.
func (p *pin) input(ev ui.InputEvent) bool {
	if p.crop != nil {
		return p.cropInput(ev)
	}
	switch ev.Kind {
	case ui.InputKeyDown:
		action := p.app.keys().shortcutAction(scopePin, ev)
		switch action {
		case "pin-close":
			if p.recognition != nil {
				p.endRecognition()
				return true
			}
			p.close()
			return true
		case "pin-edit":
			p.beginAnnotations()
			return true
		case "pin-recognize":
			p.recognize()
			return true
		case "pin-copy":
			p.copy()
			return true
		case "pin-save":
			p.save()
			return true
		case "pin-print":
			p.app.printImage(p.img)
			return true
		case "pin-crop":
			p.beginCrop()
			return true
		case "pin-lock":
			p.setPassthrough(!p.passthrough)
			return true
		case "pin-actual", "pin-actual-alt":
			p.setZoom(1)
			return true
		case "pin-more", "pin-more-alt":
			p.setZoom(p.zoom * 1.1)
			return true
		case "pin-less", "pin-less-alt":
			p.setZoom(p.zoom / 1.1)
			return true
		}
		if action != "" {
			if index := slices.Index(pinNudgeKeys[:], action); index >= 0 {
				p.nudge(directionKeys[index], ev.Mods&ui.Shift != 0)
				return true
			}
			if index := slices.Index(pinTransformKeys[:], action); index >= 0 {
				p.edit(pinOperation(index)+pinClockwise, image.Rectangle{})
				return true
			}
		}
		return false
	case ui.InputScroll:
		// The wheel zooms the picture, and Control with it makes the picture
		// see-through.
		if ev.Mods&ui.Ctrl != 0 {
			p.setOpacity(p.opacity + float64(-ev.DY)/600)
			return true
		}
		p.setZoom(p.zoom * float32(math.Pow(1.1, float64(-ev.DY/60))))
		return true
	case ui.InputZoom:
		p.setZoom(p.zoom * ev.Scale)
		return true
	}
	return false
}

// setOpacity shows the picture more or less see-through, from 0.2 to 1.
func (p *pin) setOpacity(v float64) {
	v = min(max(v, 0.2), 1)
	if p.win == nil || p.opacity == v {
		return
	}
	p.opacity = v
	p.win.SetOpacity(v)
	p.app.pinsChanged()
}

// setZoom shows the picture at another zoom, keeping its top-left corner.
func (p *pin) setZoom(z float32) {
	z = min(max(z, minPinZoom), 8)
	if math.Abs(float64(z-p.zoom)) < 0.001 {
		return
	}
	p.zoom = z
	p.resize()
	p.app.pinsChanged()
}

func (p *pin) resize() {
	if p.win == nil {
		return
	}
	b := p.win.Bounds()
	scale := p.scale()
	w, h := p.sizePts(scale)
	p.win.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: w, Height: h})
}

// scale is the display's, for the size of the window of the picture.
func (p *pin) scale() float64 {
	return mygo.Screen.DisplayNearestPoint(mygo.Point{X: p.win.Bounds().X, Y: p.win.Bounds().Y}).ScaleFactor
}

// menu is the pin's context menu.
func (p *pin) menu(m *ui.Menu) {
	keys := p.app.keys()
	if p.crop != nil {
		if keys.menuShortcut(m.Item("应用裁剪"), "apply-crop").Chosen() {
			p.finishCrop()
		}
		if keys.menuShortcut(m.Item("取消裁剪"), "pin-close").Chosen() {
			p.endCrop()
		}
		return
	}
	if keys.menuShortcut(m.Item("复制图片"), "pin-copy").Chosen() {
		p.copy()
	}
	if keys.menuShortcut(m.Item("再编辑"), "pin-edit").Chosen() {
		p.beginAnnotations()
	}
	recognizeLabel := "识别文字"
	if ocr.BarcodeSupported() {
		recognizeLabel = "识别文字与条码"
	}
	if keys.menuShortcut(m.Item(recognizeLabel), "pin-recognize").Chosen() {
		p.recognize()
	}
	if m.Item("图片内容理解…").Chosen() {
		p.app.openUnderstanding(p.img, nil)
	}
	if m.Item("在图片工作台打开…").Chosen() {
		p.app.openWorkbench(p.img)
	}
	if keys.menuShortcut(m.Item("保存图片…"), "pin-save").Chosen() {
		p.save()
	}
	if platform.PrintSupported() {
		if keys.menuShortcut(m.Item("打印…"), "pin-print").Chosen() {
			p.app.printImage(p.img)
		}
	}
	if p.text != "" && m.Item("复制原文").Chosen() {
		mygo.Clipboard.WriteText(p.text)
	}
	m.Submenu("变换", func(menu *ui.Menu) {
		for index, label := range []string{"顺时针旋转 90°", "逆时针旋转 90°", "水平镜像", "垂直镜像", "灰度", "反色"} {
			operation := pinOperation(index + 1)
			item := keys.menuShortcut(menu.Item(label), pinTransformKeys[index]).Disabled(p.editing)
			if operation == pinGray || operation == pinInvert {
				item.Checked(operation == pinGray && p.gray || operation == pinInvert && p.inverted)
			}
			if item.Chosen() {
				p.edit(operation, image.Rectangle{})
			}
		}
	})
	if keys.menuShortcut(m.Item("裁剪…"), "pin-crop").Chosen() {
		p.beginCrop()
	}
	passthroughLabel := "鼠标穿透（可从系统托盘恢复）"
	if runtime.GOOS == "darwin" {
		passthroughLabel = "鼠标穿透（可从菜单栏恢复）"
	}
	if keys.menuShortcut(m.Item(passthroughLabel), "pin-lock").Checked(p.passthrough).Chosen() {
		p.setPassthrough(!p.passthrough)
	}
	m.Separator()
	if m.Item("置顶").Checked(p.onTop).Chosen() {
		if p.win != nil {
			p.onTop = !p.onTop
			p.win.SetAlwaysOnTop(p.onTop)
			p.app.pinsChanged()
		}
	}
	if m.Item("显示高亮边框").Checked(!p.noHighlight).Chosen() {
		p.noHighlight = !p.noHighlight
		if p.app != nil {
			p.app.pinsChanged()
		}
	}
	m.Separator()
	if keys.menuShortcut(m.Item("原始大小"), "pin-actual").Chosen() {
		p.setZoom(1)
	}
	if keys.menuShortcut(m.Item("放大"), "pin-more").Chosen() {
		p.setZoom(p.zoom * 1.25)
	}
	if keys.menuShortcut(m.Item("缩小"), "pin-less").Chosen() {
		p.setZoom(p.zoom / 1.25)
	}
	m.Separator()
	if m.Item("贴图工作区…").Chosen() {
		p.app.openPinDesk(p)
	}
	if m.Item("隐藏贴图").Chosen() {
		p.setHidden(true)
	}
	if m.Item("仅本次运行").Checked(p.transient).Disabled(len(p.text) > pinTextSaveLimit).Chosen() {
		p.setTransient(!p.transient)
	}
	if keys.menuShortcut(m.Item("关闭"), "pin-close").Chosen() {
		p.close()
	}
}

// copy puts the picture on the clipboard.
func (p *pin) copy() {
	if p.editing {
		return
	}
	img, app := p.img, p.app
	go func() {
		data, err := encodePNG(img)
		if err == nil {
			err = mygo.Clipboard.WriteImage(data)
		}
		if err != nil {
			app.notify("复制失败", err.Error())
			return
		}
		go mygo.Clipboard.Flush()
		app.notify("已复制到剪贴板", fmt.Sprintf("%d × %d", img.Bounds().Dx(), img.Bounds().Dy()))
	}()
}

// save asks where the picture goes, and writes it there.
func (p *pin) save() {
	if p.editing {
		return
	}
	img, app, out := p.img, p.app, p.app.localOutput()
	go func() {
		path, err := out.write(img, "贴图", time.Now(), false, nil)
		if err != nil {
			app.notify("保存失败", err.Error())
		} else if path != "" {
			app.notify("已保存", path)
		}
	}()
}

// close closes the pin and forgets it.
func (p *pin) close() {
	if p.win != nil {
		p.win.Close()
		return
	}
	p.app.forgetPin(p)
}
