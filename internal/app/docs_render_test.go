//go:build docs

package app

// This file renders the pictures of docs/ from the app's own painting code,
// on a desktop drawn for the purpose, so that the README shows what the
// capture shows. Generate them with:
//
//	go test -tags docs -run TestRenderDocs ./internal/app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
)

// docsDesktop draws a desktop for the pictures: a wallpaper, the menu bar, a
// document window and a small panel over it.
func docsDesktop(w, h int, scale float32) *screen.Shot {
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(float32(w), float32(h)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{Angle: 155, Stops: []ui.GradientStop{
				{At: 0, Color: ui.RGB(38, 48, 86)},
				{At: 0.55, Color: ui.RGB(24, 28, 48)},
				{At: 1, Color: ui.RGB(12, 14, 24)},
			}}, 0)
			// A faint grid, as a wallpaper has.
			for x := float32(0); x < r.W; x += 40 {
				p.Fill(ui.Rect{X: x, W: 1, H: r.H}, ui.RGBA(255, 255, 255, 0.03), 0)
			}
			for y := float32(0); y < r.H; y += 40 {
				p.Fill(ui.Rect{Y: y, W: r.W, H: 1}, ui.RGBA(255, 255, 255, 0.03), 0)
			}
			// The menu bar.
			p.Fill(ui.Rect{W: r.W, H: 26}, ui.RGBA(16, 17, 22, 0.75), 0)
			p.Text(14, 5, "Pinweld", 13, ui.RGBA(255, 255, 255, 0.95))
			p.Text(90, 5, "文件", 12, ui.RGBA(255, 255, 255, 0.65))
			p.Text(128, 5, "编辑", 12, ui.RGBA(255, 255, 255, 0.65))
			p.Text(166, 5, "窗口", 12, ui.RGBA(255, 255, 255, 0.65))
			p.Text(r.W-64, 5, "10:24", 12, ui.RGBA(255, 255, 255, 0.75))

			// The document window.
			win := ui.Rect{X: 26, Y: 44, W: 708, H: 496}
			p.Shadow(win, 14, 0, 18, 40, 4, ui.RGBA(0, 0, 0, 0.45))
			p.Fill(win, ui.RGB(30, 31, 37), 14)
			p.Stroke(win, ui.RGBA(255, 255, 255, 0.09), 14, 1)
			for i, c := range []ui.Color{ui.RGB(255, 95, 87), ui.RGB(255, 189, 46), ui.RGB(40, 200, 64)} {
				p.Fill(ui.Rect{X: win.X + 18 + float32(i)*18, Y: win.Y + 14, W: 10, H: 10}, c, 5)
			}
			p.Text(win.X+win.W/2-80, win.Y+11, "Pinweld — 截图与贴图", 12.5, ui.RGBA(255, 255, 255, 0.75))

			// The sidebar.
			side := ui.Rect{X: win.X + 1, Y: win.Y + 34, W: 170, H: win.H - 35}
			p.Fill(side, ui.RGB(25, 26, 32), 0)
			p.Text(side.X+16, side.Y+16, "文件", 11, ui.RGBA(255, 255, 255, 0.4))
			for i, name := range []string{"README.md", "app.go", "overlay.go", "toolbar.go", "annot.go", "export.go", "settings.go"} {
				y := side.Y + 40 + float32(i)*26
				if i == 2 {
					p.Fill(ui.Rect{X: side.X + 8, Y: y - 5, W: side.W - 16, H: 24}, ui.RGBA(255, 255, 255, 0.07), 6)
				}
				p.Text(side.X+20, y, name, 12, ui.RGBA(255, 255, 255, 0.7))
			}

			// The document.
			x := win.X + 196
			y := win.Y + 52
			p.Text(x, y, "Pinweld 核心能力", 21, ui.RGBA(255, 255, 255, 0.95))
			p.Text(x, y+38, "控件级识别、跨屏一次框选、标注旋转与吸附，文字识别的表格列对齐。", 12.5, ui.RGBA(255, 255, 255, 0.55))
			p.Text(x, y+58, "下面这张表是识别结果的排列：每格一列，制表符分开。", 12.5, ui.RGBA(255, 255, 255, 0.55))

			// A table of three columns.
			top := y + 90
			p.Fill(ui.Rect{X: x - 10, Y: top - 10, W: 450, H: 140}, ui.RGBA(255, 255, 255, 0.04), 8)
			p.Stroke(ui.Rect{X: x - 10, Y: top - 10, W: 450, H: 140}, ui.RGBA(255, 255, 255, 0.08), 8, 1)
			for i, s := range []string{"工具", "按键", "说明"} {
				p.Text(x+float32(i)*150, top+8, s, 12, ui.RGBA(255, 255, 255, 0.45))
			}
			p.Fill(ui.Rect{X: x - 10, Y: top + 30, W: 450, H: 1}, ui.RGBA(255, 255, 255, 0.10), 0)
			for i, s := range []string{"矩形", "R", "圆角 14 点"} {
				p.Text(x+float32(i)*150, top+44, s, 13, ui.RGBA(255, 255, 255, 0.85))
			}
			for i, s := range []string{"箭头", "A", "吸附到边缘"} {
				p.Text(x+float32(i)*150, top+78, s, 13, ui.RGBA(255, 255, 255, 0.85))
			}
			p.Text(x, top+118, "文字识别会把表格读成可粘贴的单元格，粘进表格软件仍是三列。", 12, ui.RGBA(255, 255, 255, 0.45))

			// A small panel over the window: the settings.
			panel := ui.Rect{X: win.X + win.W - 250, Y: win.Y + 90, W: 236, H: 176}
			p.Shadow(panel, 12, 0, 16, 32, 2, ui.RGBA(0, 0, 0, 0.5))
			p.Fill(panel, ui.RGBA(46, 47, 54, 0.98), 12)
			p.Stroke(panel, ui.RGBA(255, 255, 255, 0.10), 12, 1)
			p.Text(panel.X+18, panel.Y+14, "截图快捷键", 12.5, ui.RGBA(255, 255, 255, 0.8))
			field := ui.Rect{X: panel.X + 18, Y: panel.Y + 36, W: panel.W - 36, H: 28}
			p.Fill(field, ui.RGBA(255, 255, 255, 0.07), 6)
			p.Text(field.X+8, field.Y+6, shortcutExample(), 12, ui.RGBA(255, 255, 255, 0.85))
			p.Text(panel.X+18, panel.Y+78, "识别窗口里的控件", 12.5, ui.RGBA(255, 255, 255, 0.8))
			box := ui.Rect{X: panel.X + 18, Y: panel.Y + 100, W: 16, H: 16}
			p.Fill(box, ui.RGB(10, 132, 255), 4)
			p.StrokePolyline([][2]float32{{box.X + 4, box.Y + 8}, {box.X + 7, box.Y + 11}, {box.X + 12, box.Y + 5}}, 1.8, ui.RGBA(255, 255, 255, 1))
			p.Text(panel.X+42, panel.Y+100, "辅助功能已授权", 12, ui.RGBA(255, 255, 255, 0.65))
			save := ui.Rect{X: panel.X + panel.W - 90, Y: panel.Y + panel.H - 42, W: 72, H: 28}
			p.Fill(save, ui.RGB(10, 132, 255), 7)
			p.Text(save.X+22, save.Y+6, "保存", 12.5, ui.RGBA(255, 255, 255, 1))
		})
	}, w, h, scale)
	return &screen.Shot{Display: screen.Display{Bounds: image.Rect(0, 0, w, h), Scale: float64(scale), Primary: true}, Image: img}
}

// docsSelection makes the overlay of a display, with the pictures of a
// capture and the settings of a demonstration.
func docsSelection(shot *screen.Shot) *overlay {
	o := testOverlay(shot.Display.Bounds.Dx(), shot.Display.Bounds.Dy())
	o.shot = shot
	o.bmp = ui.NewBitmap(shot.Image)
	o.ready = true
	o.color = palette[0]
	o.width = defaultStrokeWidth
	o.fontSize = defaultFontSize
	o.block = defaultMosaicBlock
	o.corner = 14
	return o
}

// renderOverlay renders one display of a capture as its window paints it.
func renderOverlay(o *overlay, showToolbar bool) *image.RGBA {
	return ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(float32(o.size.X), float32(o.size.Y)).Draw(func(p *ui.Painter, r ui.Rect) {
			o.paint(p, r)
			if showToolbar && o.tb.panel.W > 0 {
				o.paintToolbar(p, o.tb.panel.rect())
			}
		})
	}, o.size.X, o.size.Y, float32(o.shot.Display.Scale))
}

// writePNG writes an image to the docs folder.
func writePNG(t *testing.T, path string, img *image.RGBA) {
	t.Helper()
	if img == nil {
		t.Fatalf("%s: nothing to write", path)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

// TestRenderDocs writes the pictures the README shows.
func TestRenderDocs(t *testing.T) {
	// The capture window: a region of a document, with every kind of
	// annotation on it, and the toolbar below.
	const w, h = 760, 560
	shot := docsDesktop(w, h, 2)
	o := docsSelection(shot)
	o.sel = box{X: 190, Y: 150, W: 500, H: 240}
	o.hasSel = true
	o.tool = toolRect
	o.ptrKnown = false
	o.annots.list = []annot{
		{tool: toolRect, color: palette[0], width: 4, data: cornerRadius(14), from: pt{X: 208, Y: 212}, to: pt{X: 402, Y: 256}},
		{tool: toolArrow, color: palette[1], width: 4, from: pt{X: 600, Y: 352}, to: pt{X: 512, Y: 248}},
		{tool: toolText, color: palette[4], width: 2, from: pt{X: 410, Y: 330}, to: pt{X: 410, Y: 330}, data: textMark{value: "列已经对齐", size: 18}},
		{tool: toolNumber, color: palette[0], width: 3, data: badgeNumber(1), from: pt{X: 650, Y: 320}, to: pt{X: 650, Y: 320}},
		{tool: toolMosaic, width: 2, from: pt{X: 208, Y: 298}, to: pt{X: 344, Y: 320}},
	}
	// The mosaic takes its blocks from the picture under it.
	startMosaic(o.sess, &o.annots.list[4])
	finishMosaic(o.sess, &o.annots.list[4])
	o.tb = o.layoutToolbar()
	// The name of a tool shows over the one under the pointer.
	for i, it := range o.tb.items {
		if it.action == actTool && it.tool == toolArrow {
			o.tb.hover = i
		}
	}
	writePNG(t, filepath.Join("..", "..", "docs", "screenshot.png"), renderOverlay(o, true))

	// What a click would pick: a window, and a control inside it.
	hover := docsSelection(shot)
	hover.sel = box{}
	hover.hasSel = false
	hover.tool = toolSelect
	hover.hover = box{X: 484, Y: 134, W: 236, H: 176}
	hover.hoverWin = &screen.Window{Owner: "Pinweld", Title: "Pinweld 设置"}
	hover.control = &controlQuery{ready: true, bounds: box{X: 630, Y: 268, W: 72, H: 28}, label: "按钮 保存"}
	hover.hasHover = true
	hover.ptr = pt{X: 666, Y: 282}
	hover.ptrKnown = false
	writePNG(t, filepath.Join("..", "..", "docs", "window-hover.png"), renderOverlay(hover, false))

	// Two displays, and one selection across both.
	leftShot := docsDesktop(w, h, 2)
	rightShot := docsDesktop(w, h, 2)
	rightShot.Display.Bounds = image.Rect(w, 0, 2*w, h)
	left := docsSelection(leftShot)
	right := docsSelection(rightShot)
	right.sess = left.sess
	right.editor = left.editor
	right.shot = rightShot
	right.bmp = ui.NewBitmap(rightShot.Image)
	left.sess.overlays = append(left.sess.overlays, right)
	// The selection begins on the left display and ends on the right.
	left.sel = box{X: w - 160, Y: 150, W: 340, H: 300}
	left.hasSel = true
	left.tool = toolArrow
	left.annots.list = []annot{
		{tool: toolArrow, color: palette[1], width: 4, from: pt{X: w - 90, Y: 400}, to: pt{X: w + 150, Y: 270}},
		{tool: toolText, color: palette[4], width: 2, from: pt{X: w + 60, Y: 420}, to: pt{X: w + 60, Y: 420}, data: textMark{value: "一次框选，两屏都进", size: 18}},
	}
	// The toolbar belongs to the display showing the most of the selection.
	left.tb = toolbarLayout{}
	right.tb = right.layoutToolbar()
	// Render each display and put the two side by side, as two windows.
	l := renderOverlay(left, false)
	rr := renderOverlay(right, true)
	joined := image.NewRGBA(image.Rect(0, 0, l.Bounds().Dx()+rr.Bounds().Dx(), l.Bounds().Dy()))
	copyPixels(joined, image.Rect(0, 0, l.Bounds().Dx(), l.Bounds().Dy()), l, l.Bounds())
	copyPixels(joined, image.Rect(l.Bounds().Dx(), 0, joined.Bounds().Dx(), joined.Bounds().Dy()), rr, rr.Bounds())
	writePNG(t, filepath.Join("..", "..", "docs", "cross-display.png"), joined)
}
