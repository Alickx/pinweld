package main

import (
	"crypto/rand"
	"fmt"
	"image"
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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
		paintPinCrop(paint, rect, p.crop)
	}
	if p.recognition != nil {
		paint.Fill(ui.Rect{W: min(rect.W, 152), H: 23}, ui.RGBA(0, 0, 0, .75), 3)
		paint.Text(6, 3, "正在本地识别…", 12, ui.RGB(255, 255, 255))
	}
}

// input handles the wheel, the keys and the presses of a pin.
func (p *pin) input(ev ui.InputEvent) bool {
	if p.crop != nil {
		return p.cropInput(ev)
	}
	switch ev.Kind {
	case ui.InputKeyDown:
		caps := ev.Mods&ui.Cmd != 0
		switch {
		case ev.Key == ui.KeyEscape, ev.Key == ui.KeyW && caps:
			if p.recognition != nil && ev.Key == ui.KeyEscape {
				p.endRecognition()
				return true
			}
			p.close()
			return true
		case ev.Key == ui.KeySpace && ev.Mods == 0:
			p.beginAnnotations()
			return true
		case ev.Key == ui.KeyR && caps:
			p.recognize()
			return true
		case ev.Key == ui.KeyC && caps:
			p.copy()
			return true
		case ev.Key == ui.KeyS && caps:
			p.save()
			return true
		case ev.Key == ui.KeyP && caps:
			p.app.printImage(p.img)
			return true
		case ev.Mods == 0 && ev.Key >= ui.Key1 && ev.Key <= ui.Key6:
			p.edit(pinOperation(ev.Key-ui.Key1+1), image.Rectangle{})
			return true
		case ev.Mods == 0 && ev.Key == ui.KeyX:
			p.beginCrop()
			return true
		case ev.Mods == 0 && ev.Key == ui.KeyL:
			p.setPassthrough(!p.passthrough)
			return true
		case ev.Key == ui.KeyLeft || ev.Key == ui.KeyRight || ev.Key == ui.KeyUp || ev.Key == ui.KeyDown:
			p.nudge(ev.Key, ev.Mods&ui.Shift != 0)
			return true
		case ev.Key == ui.Key0:
			p.setZoom(1)
			return true
		case ev.Key == ui.KeyEqual || ev.Key == ui.KeyMinus:
			if ev.Key == ui.KeyEqual {
				p.setZoom(p.zoom * 1.1)
			} else {
				p.setZoom(p.zoom / 1.1)
			}
			return true
		}
		return false
	case ui.InputScroll:
		// The wheel zooms the picture, as Snipaste's does, and Control with
		// it makes the picture see-through.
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
	if p.crop != nil {
		if m.Item("应用裁剪").Shortcut(0, ui.KeyEnter).Chosen() {
			p.finishCrop()
		}
		if m.Item("取消裁剪").Shortcut(0, ui.KeyEscape).Chosen() {
			p.endCrop()
		}
		return
	}
	if m.Item("复制图片").Shortcut(ui.Cmd, ui.KeyC).Chosen() {
		p.copy()
	}
	if m.Item("再编辑").Shortcut(0, ui.KeySpace).Chosen() {
		p.beginAnnotations()
	}
	if m.Item("识别文字与条码").Shortcut(ui.Cmd, ui.KeyR).Chosen() {
		p.recognize()
	}
	if m.Item("图片内容理解…").Chosen() {
		p.app.openUnderstanding(p.img, nil)
	}
	if m.Item("在图片工作台打开…").Chosen() {
		p.app.openWorkbench(p.img)
	}
	if m.Item("保存图片…").Shortcut(ui.Cmd, ui.KeyS).Chosen() {
		p.save()
	}
	if m.Item("打印…").Shortcut(ui.Cmd, ui.KeyP).Chosen() {
		p.app.printImage(p.img)
	}
	if p.text != "" && m.Item("复制原文").Chosen() {
		mygo.Clipboard.WriteText(p.text)
	}
	m.Submenu("变换", func(menu *ui.Menu) {
		for index, label := range []string{"顺时针旋转 90°", "逆时针旋转 90°", "水平镜像", "垂直镜像", "灰度", "反色"} {
			operation := pinOperation(index + 1)
			item := menu.Item(label).Shortcut(0, ui.Key1+ui.Key(index)).Disabled(p.editing)
			if operation == pinGray || operation == pinInvert {
				item.Checked(operation == pinGray && p.gray || operation == pinInvert && p.inverted)
			}
			if item.Chosen() {
				p.edit(operation, image.Rectangle{})
			}
		}
	})
	if m.Item("裁剪…").Shortcut(0, ui.KeyX).Chosen() {
		p.beginCrop()
	}
	if m.Item("鼠标穿透（可从菜单栏恢复）").Shortcut(0, ui.KeyL).Checked(p.passthrough).Chosen() {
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
	if m.Item("原始大小").Shortcut(ui.Cmd, ui.Key0).Chosen() {
		p.setZoom(1)
	}
	if m.Item("放大").Shortcut(ui.Cmd, ui.KeyEqual).Chosen() {
		p.setZoom(p.zoom * 1.25)
	}
	if m.Item("缩小").Shortcut(ui.Cmd, ui.KeyMinus).Chosen() {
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
	if m.Item("关闭").Shortcut(0, ui.KeyEscape).Chosen() {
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
