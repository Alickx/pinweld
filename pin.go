package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// pin is a picture pinned to the screen: a window of its own, over every
// other, that the user can move, zoom and copy from.
type pin struct {
	app  *app
	win  *mygo.Window
	img  *image.RGBA
	bmp  *ui.Bitmap
	zoom float32
	// opacity is how see-through the picture shows, 1 for solid.
	opacity     float64
	hover       bool
	noHighlight bool
}

// pinImage shows img on the screen at the point at, in screen coordinates,
// with the picture's scale: one point of the screen is one pixel of img
// divided by scale.
func (a *app) pinImage(img *image.RGBA, at image.Point, scale float64) *pin {
	if img == nil {
		return nil
	}
	p := &pin{app: a, img: img, bmp: ui.NewBitmap(img), zoom: 1, opacity: 1}
	a.pins = append(a.pins, p)
	w, h := p.sizePts(scale)
	p.win = mygo.NewWindow(mygo.WindowOptions{
		Title:             "贴图",
		Frameless:         true,
		CornerRadius:      16,
		Panel:             true,
		AlwaysOnTop:       true,
		Hidden:            true,
		Width:             w,
		Height:            h,
		Content:           ui.View(p.view),
		DisableFullScreen: true,
		DisableResize:     true,
	})
	p.win.SetBounds(mygo.Rectangle{X: at.X, Y: at.Y, Width: w, Height: h})
	p.win.Show()
	return p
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
	radius := float32(0)
	if p.win != nil {
		radius = float32(p.win.CornerRadius())
	}
	root := ui.Box(c).Fill().Cursor(ui.CursorMove).
		ContextMenu(p.menu).
		HandleInput(p.input).
		Focusable().AutoFocus().
		Draw(func(paint *ui.Painter, r ui.Rect) {
			p.paint(paint, r, radius)
		})
	root.Children(func() {
		if ui.Box(c.Key("drag")).Fill().DragWindow().WindowDoubleClicked() {
			p.close()
		}
	})
	p.hover = root.Hovered()
}

func (p *pin) paint(paint *ui.Painter, rect ui.Rect, radius float32) {
	paint.Image(p.bmp, rect, ui.FillBox)
	if p.hover && !p.noHighlight {
		paint.Stroke(rect, ui.RGBA(10, 132, 255, 0.85), radius, 2)
	}
}

// input handles the wheel, the keys and the presses of a pin.
func (p *pin) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputKeyDown:
		caps := ev.Mods&ui.Cmd != 0
		switch {
		case ev.Key == ui.KeyEscape, ev.Key == ui.KeyW && caps:
			p.close()
			return true
		case ev.Key == ui.KeyC && caps:
			p.copy()
			return true
		case ev.Key == ui.KeyS && caps:
			p.save()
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
	p.opacity = v
	p.win.SetOpacity(v)
}

// setZoom shows the picture at another zoom, keeping its top-left corner.
func (p *pin) setZoom(z float32) {
	z = min(max(z, 0.1), 8)
	if math.Abs(float64(z-p.zoom)) < 0.001 {
		return
	}
	p.zoom = z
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
	if m.Item("复制图片").Shortcut(ui.Cmd, ui.KeyC).Chosen() {
		p.copy()
	}
	if m.Item("保存图片…").Shortcut(ui.Cmd, ui.KeyS).Chosen() {
		p.save()
	}
	m.Separator()
	if m.Item("置顶").Checked(p.win != nil && p.win.IsAlwaysOnTop()).Chosen() {
		if p.win != nil {
			p.win.SetAlwaysOnTop(!p.win.IsAlwaysOnTop())
		}
	}
	if m.Item("显示高亮边框").Checked(!p.noHighlight).Chosen() {
		p.noHighlight = !p.noHighlight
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
	if m.Item("关闭").Shortcut(0, ui.KeyEscape).Chosen() {
		p.close()
	}
}

// copy puts the picture on the clipboard.
func (p *pin) copy() {
	data, err := encodePNG(p.img)
	if err != nil {
		p.app.notify("复制失败", err.Error())
		return
	}
	if err := mygo.Clipboard.WriteImage(data); err != nil {
		p.app.notify("复制失败", err.Error())
		return
	}
	go mygo.Clipboard.Flush()
	p.app.notify("已复制到剪贴板", fmt.Sprintf("%d × %d", p.img.Bounds().Dx(), p.img.Bounds().Dy()))
}

// save asks where the picture goes, and writes it there.
func (p *pin) save() {
	data, err := encodePNG(p.img)
	if err != nil {
		p.app.notify("保存失败", err.Error())
		return
	}
	name := "贴图_" + time.Now().Format("2006-01-02_15-04-05") + ".png"
	dir := p.app.saveDir()
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "保存贴图",
			DefaultPath: filepath.Join(dir, name),
			Filters:     []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}},
		})
		if err != nil || path == "" {
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			p.app.notify("保存失败", err.Error())
			return
		}
		p.app.notify("已保存", path)
	}()
}

// close closes the pin and forgets it.
func (p *pin) close() {
	if p.win != nil {
		p.win.Close()
		p.win = nil
	}
	p.bmp = nil
	p.app.forgetPin(p)
}
