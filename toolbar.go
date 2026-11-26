package main

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/ui"
)

// tbAction is what a toolbar button does.
type tbAction int

const (
	actTool tbAction = iota
	actColor
	actWidth
	actFont
	actMosaic
	actCorner
	actSnap
	actUndo
	actRedo
	actCopy
	actSave
	actPin
	actRecognize
	actClose
)

// tbItem is a button of the toolbar.
type tbItem struct {
	b      box
	action tbAction
	// tool is the tool actTool picks, drawn as its icon.
	tool tool
	// swatch is the color of an actColor button, width the stroke of an
	// actWidth button, size the font, mosaic block or corner radius of its
	// own.
	swatch ui.Color
	width  float32
	size   float32
	// active marks the choice in effect, off one that does nothing now.
	active  bool
	enabled bool
}

// tooltip returns what the button does, with its key, for the bubble above
// it.
func (it tbItem) tooltip() string {
	switch it.action {
	case actTool:
		return it.tool.label() + "　" + toolKey(it.tool)
	case actUndo:
		return "撤销　⌘Z"
	case actRedo:
		return "重做　⇧⌘Z"
	case actCopy:
		return "复制　⏎"
	case actSave:
		return "保存　⌘S"
	case actPin:
		return "贴图　⌘T"
	case actRecognize:
		return "识别文字　⌘R"
	case actClose:
		return "取消　Esc"
	case actCorner:
		if it.size <= 0 {
			return "直角"
		}
		return "圆角"
	case actSnap:
		return "吸附对齐"
	case actColor:
		return fmt.Sprintf("颜色 #%02X%02X%02X", it.swatch.R, it.swatch.G, it.swatch.B)
	case actWidth:
		return "线宽"
	case actFont:
		return "字号"
	case actMosaic:
		return "马赛克块"
	}
	return ""
}

// actionIcon returns the icon of an action.
func actionIcon(a tbAction) icon {
	switch a {
	case actUndo:
		return iconUndo
	case actRedo:
		return iconRedo
	case actCopy:
		return iconCopy
	case actSave:
		return iconSave
	case actPin:
		return iconPin
	case actRecognize:
		return iconRecognize
	case actClose:
		return iconClose
	case actSnap:
		return iconSnap
	}
	return iconSparkles
}

// palette is the colors the toolbar offers.
var palette = []ui.Color{
	ui.RGB(255, 59, 48),
	ui.RGB(255, 149, 0),
	ui.RGB(255, 204, 0),
	ui.RGB(52, 199, 89),
	ui.RGB(10, 132, 255),
	ui.RGB(175, 82, 222),
	ui.RGB(255, 255, 255),
	ui.RGB(0, 0, 0),
}

// strokeWidths are the widths the toolbar offers.
var strokeWidths = []float32{2, 4, 6}

// fontSizes are the text sizes the toolbar offers.
var fontSizes = []float32{14, 20, 28}

// mosaicBlocks are the block sizes a mosaic offers, in pixels.
var mosaicBlocks = []int{8, 14, 24}

// cornerRadii are the corners a rectangle offers: sharp, and rounded.
var cornerRadii = []float32{0, 14}

// toolRow lists the tools in the order the toolbar shows them.
var toolRow = []tool{toolSelect, toolRect, toolEllipse, toolArrow, toolPen, toolMarker, toolText, toolMosaic, toolNumber, toolEraser}

// toolbarLayout is where the toolbar of an overlay is, and its buttons: it
// sits under the selection, over it when there is no room, and holds a
// second row of options for the tool in effect.
type toolbarLayout struct {
	panel box
	items []tbItem
	// seps are where the separators between groups of buttons are, in the
	// panel's points; seps2 those of the options row.
	seps, seps2 []float32
	// row2 tells whether the options row shows.
	row2 bool
	// hover is the item under the pointer, -1 for none.
	hover int
}

const (
	tbButton = 32
	tbGap    = 2
	tbPad    = 8
	tbRow2   = 30
)

// optionsRow reports whether the toolbar shows the options of the tool in
// effect.
func (o *overlay) optionsRow() bool {
	return o.tool.drawable() && o.tool != toolEraser
}

// layoutToolbar computes the toolbar of an overlay: which buttons it has,
// and where, from the part of the selection its window shows and the tool
// in effect.
func (o *overlay) layoutToolbar() toolbarLayout {
	area := o.area()
	sel := o.toViewBox(o.sel).intersected(area)
	if sel.empty() {
		sel = box{X: area.W / 2, Y: area.H / 2, W: 1, H: 1}
	}
	var out toolbarLayout
	out.hover = -1
	row2 := o.optionsRow()
	out.row2 = row2
	height := float32(tbButton + 2*tbPad)
	if row2 {
		height += tbRow2
	}

	// First row: the tools, then the actions.
	x := float32(tbPad)
	y := float32(tbPad)
	add := func(it tbItem) {
		it.b = box{X: x, Y: y, W: tbButton, H: tbButton}
		x += tbButton + tbGap
		out.items = append(out.items, it)
	}
	sep := func() {
		x += 6
		out.seps = append(out.seps, x-4)
	}
	for _, t := range toolRow {
		add(tbItem{action: actTool, tool: t, active: o.tool == t, enabled: true})
	}
	sep()
	add(tbItem{action: actUndo, enabled: o.annots.canUndo()})
	add(tbItem{action: actRedo, enabled: o.annots.canRedo()})
	sep()
	for _, act := range []tbAction{actCopy, actSave, actPin, actRecognize, actClose} {
		add(tbItem{action: act, enabled: true})
	}
	width := x - tbGap + tbPad

	// Second row: the options of the tool in effect.
	if row2 {
		y2 := float32(tbPad + tbButton + 2)
		cy := y2 + (tbRow2-20)/2
		x = tbPad
		size := float32(20)
		for _, c := range palette {
			it := tbItem{action: actColor, swatch: c, enabled: true, active: sameColor(o.color, c)}
			it.b = box{X: x, Y: cy, W: size, H: size}
			x += size + 6
			out.items = append(out.items, it)
		}
		x += 4
		out.seps2 = append(out.seps2, x-2)
		if o.tool == toolText {
			for _, fs := range fontSizes {
				it := tbItem{action: actFont, size: fs, enabled: true, active: o.fontSize == fs}
				it.b = box{X: x, Y: y2, W: 26, H: tbRow2}
				x += 26 + 2
				out.items = append(out.items, it)
			}
		} else if o.tool == toolMosaic {
			for _, bs := range mosaicBlocks {
				it := tbItem{action: actMosaic, size: float32(bs), enabled: true, active: o.block == bs}
				it.b = box{X: x, Y: y2, W: 26, H: tbRow2}
				x += 26 + 2
				out.items = append(out.items, it)
			}
		} else {
			for _, w := range strokeWidths {
				it := tbItem{action: actWidth, width: w, enabled: true, active: o.width == w}
				it.b = box{X: x, Y: y2 + tbRow2/2 - 10, W: 26, H: 20}
				x += 26 + 2
				out.items = append(out.items, it)
			}
			if o.tool == toolRect {
				x += 6
				out.seps2 = append(out.seps2, x-4)
				for _, r := range cornerRadii {
					it := tbItem{action: actCorner, size: r, enabled: true, active: o.corner == r}
					it.b = box{X: x, Y: y2, W: 28, H: tbRow2}
					x += 28 + 2
					out.items = append(out.items, it)
				}
			}
		}
		x += 6
		out.seps2 = append(out.seps2, x-4)
		it := tbItem{action: actSnap, enabled: true, active: o.snap}
		it.b = box{X: x, Y: y2, W: 28, H: tbRow2}
		x += 28
		out.items = append(out.items, it)
		width = max(width, x+tbPad)
	}

	// Where it goes: under the selection, above when there is no room, then
	// inside its bottom edge when neither fits. The hint at the bottom of
	// the window moves out of the toolbar's way.
	px := sel.center().X - width/2
	py := sel.maxY() + 10
	if py+height > area.H-8 {
		py = sel.Y - height - 10
	}
	if py < 8 {
		py = min(sel.maxY()-height-10, area.H-height-8)
	}
	if py < 8 {
		py = 8
	}
	px = min(max(px, 8), area.W-width-8)
	out.panel = box{X: px, Y: py, W: width, H: height}
	for i := range out.items {
		out.items[i].b.X += px
		out.items[i].b.Y += py
	}
	for i := range out.seps {
		out.seps[i] += px
	}
	for i := range out.seps2 {
		out.seps2[i] += px
	}
	return out
}

// itemAt returns the toolbar button under p, in display points.
func (t toolbarLayout) itemAt(p pt) (tbItem, bool) {
	if !t.panel.inset(-4).contains(p) {
		return tbItem{}, false
	}
	for _, it := range t.items {
		if it.b.inset(-1).contains(p) {
			return it, true
		}
	}
	return tbItem{}, true
}

// sameColor reports whether two colors are the same, ignoring alpha.
func sameColor(a, b ui.Color) bool {
	return a.R == b.R && a.G == b.G && a.B == b.B
}

// paintToolbar draws the toolbar of an overlay, the pointer of which is at
// (px, py) in display points.
func (o *overlay) paintToolbar(p *ui.Painter, r ui.Rect) {
	tb := o.tb
	// A hint of light at the top of the panel, as a raised surface has.
	p.FillGradient(r, ui.LinearGradient{
		Angle: 180,
		Stops: []ui.GradientStop{
			{At: 0, Color: ui.RGBA(255, 255, 255, 0.07)},
			{At: 0.55, Color: ui.RGBA(255, 255, 255, 0)},
		},
	}, 14)
	// The separators between the groups of buttons.
	for _, x := range append(append([]float32{}, tb.seps...), tb.seps2...) {
		top := tb.panel.Y + tbPad
		height := float32(tbButton)
		if containsFloat(tb.seps2, x) {
			top = tb.panel.Y + tbPad + tbButton + 4
			height = tbRow2 - 8
		}
		p.Fill(ui.Rect{X: x, Y: top, W: 1, H: height}, ui.RGBA(255, 255, 255, 0.10), 0)
	}
	hovered, hasHover := tb.itemAt(o.ptr)
	for _, it := range tb.items {
		rr := it.b.rect()
		hot := hasHover && sameItem(it, hovered)
		bg := ui.RGBA(0, 0, 0, 0)
		switch {
		case it.active && it.action == actTool:
			bg = ui.RGBA(10, 132, 255, 0.95)
		case it.active && (it.action == actCorner || it.action == actSnap):
			bg = ui.RGBA(10, 132, 255, 0.22)
		case hot && it.enabled:
			bg = ui.RGBA(255, 255, 255, 0.14)
		}
		if bg.A != 0 {
			p.Fill(rr, bg, 7)
		}
		faded := !it.enabled
		switch it.action {
		case actTool:
			c := ui.RGBA(255, 255, 255, opacity(faded, 1))
			if it.active {
				c = ui.RGBA(255, 255, 255, 1)
			}
			paintIcon(p, rr, toolIcon(it.tool), c)
		case actUndo, actRedo, actCopy, actSave, actPin, actRecognize, actClose:
			c := ui.RGBA(255, 255, 255, opacity(faded, 0.95))
			if it.action == actClose && hot {
				c = ui.RGBA(255, 190, 190, 1)
			}
			paintIcon(p, rr, actionIcon(it.action), c)
		case actSnap:
			c := ui.RGBA(255, 255, 255, 0.9)
			if it.active {
				c = ui.RGBA(10, 132, 255, 1)
			}
			paintIcon(p, insetRect(rr, 2), iconSnap, c)
		case actCorner:
			c := ui.RGBA(255, 255, 255, 0.85)
			if it.active {
				c = ui.RGBA(10, 132, 255, 1)
			}
			ic := iconSharp
			if it.size > 0 {
				ic = iconRounded
			}
			paintIcon(p, insetRect(rr, 1), ic, c)
		case actColor:
			c := it.swatch
			p.Fill(rr, c, rr.W/2)
			if sameColor(c, ui.RGB(255, 255, 255)) || sameColor(c, ui.RGB(0, 0, 0)) {
				p.Stroke(rr, ui.RGBA(255, 255, 255, 0.25), rr.W/2, 1)
			}
			if it.active {
				p.Stroke(ui.Rect{X: rr.X - 3, Y: rr.Y - 3, W: rr.W + 6, H: rr.H + 6}, ui.RGBA(255, 255, 255, 1), rr.W/2+3, 1.5)
			}
		case actWidth:
			c := ui.RGBA(255, 255, 255, 0.9)
			if it.active {
				c = ui.RGBA(10, 132, 255, 1)
				p.Fill(rr, ui.RGBA(255, 255, 255, 0.12), 6)
			}
			p.Fill(ui.Rect{X: rr.X + 2, Y: rr.Y + rr.H/2 - it.width/2, W: rr.W - 4, H: it.width}, c, it.width/2)
		case actFont, actMosaic:
			label := strconv.Itoa(int(it.size))
			c := ui.RGBA(255, 255, 255, 0.9)
			if it.active {
				c = ui.RGBA(10, 132, 255, 1)
				p.Fill(rr, ui.RGBA(255, 255, 255, 0.12), 6)
			}
			w, h := p.MeasureText(0, ui.Span{Text: label, Size: 12, Weight: 600, Color: c})
			p.Text(rr.X+(rr.W-w)/2, rr.Y+(rr.H-h)/2, label, 12, c)
		}
	}
}

// insetRect shrinks a painter's rectangle by d on every side.
func insetRect(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: max(r.W-2*d, 0), H: max(r.H-2*d, 0)}
}

// containsFloat reports whether list holds v.
func containsFloat(list []float32, v float32) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// opacity returns the alpha of something faded out.
func opacity(faded bool, v float32) float32 {
	if faded {
		return v * 0.35
	}
	return v
}

// sameItem reports whether two toolbar items are the same button.
func sameItem(a, b tbItem) bool { return a.action == b.action && a.b == b.b }

// toolbarInput handles clicks on the toolbar.
func (o *overlay) toolbarInput(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerMove:
		o.ptr, o.ptrKnown = pt{X: ev.X + o.tb.panel.X, Y: ev.Y + o.tb.panel.Y}, true
		o.tb.hover = -1
		for i, it := range o.tb.items {
			if it.b.inset(-1).contains(o.ptr) {
				o.tb.hover = i
				break
			}
		}
		return true
	case ui.InputPointerDown:
		item, ok := o.tb.itemAt(pt{X: ev.X + o.tb.panel.X, Y: ev.Y + o.tb.panel.Y})
		if ok && item.enabled {
			o.act(item)
		}
		return true
	case ui.InputPointerUp:
		return true
	}
	return false
}

// act runs a toolbar button.
func (o *overlay) act(it tbItem) {
	if !it.enabled {
		return
	}
	switch it.action {
	case actTool:
		o.tool = it.tool
		if it.tool != toolEraser && it.tool != toolSelect {
			o.flash(it.tool.label() + "：在选区内拖动")
		}
	case actColor:
		o.color = it.swatch
	case actWidth:
		o.width = it.width
	case actFont:
		o.fontSize = it.size
	case actMosaic:
		o.block = int(it.size)
	case actCorner:
		o.corner = it.size
	case actSnap:
		o.snap = !o.snap
	case actUndo:
		o.annots.undo()
	case actRedo:
		o.annots.redo()
	case actCopy:
		o.copyAndClose()
	case actSave:
		o.saveAndClose()
	case actPin:
		o.pinAndClose()
	case actRecognize:
		o.recognize()
	case actClose:
		o.cancel()
	}
}
