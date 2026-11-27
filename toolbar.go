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
	actMosaicShape
	actCorner
	actSnap
	actUndo
	actRedo
	actCopy
	actSave
	actPin
	actRecognize
	actClose
	actDimensions
	actQuickSave
	actDash
	actOpacity
	actApplyProject
	actQuickAccess
	actRoundedCapture
	actPrint
	actSticker
	actPrivacy
	actScroll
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
	swatch  ui.Color
	width   float32
	size    float32
	shape   mosaicShape
	sticker stickerID
	// active marks the choice in effect, off one that does nothing now.
	active  bool
	enabled bool
}

// tooltip returns what the button does, with its key, for the bubble above
// it.
func (it tbItem) tooltip(keys *prefs) string {
	var id string
	if it.action == actTool {
		id = toolKeys[it.tool]
	} else {
		id = toolbarShortcuts[it.action]
	}
	label := it.label()
	if hint := keys.chord(id).format(true); hint != "" {
		label += "　" + hint
	}
	return label
}

var toolbarShortcuts = [actScroll + 1]string{
	actUndo: "undo", actRedo: "redo", actCopy: "confirm", actSave: "save", actPrint: "print",
	actPrivacy: "privacy", actPin: "pin", actRecognize: "understand", actScroll: "scroll", actClose: "cancel",
	actDimensions: "dimensions", actQuickSave: "quick-save", actApplyProject: "apply-project",
	actQuickAccess: "quick-access", actRoundedCapture: "rounded",
}

func (it tbItem) label() string {
	switch it.action {
	case actTool:
		return it.tool.label()
	case actUndo:
		return "撤销"
	case actRedo:
		return "重做"
	case actCopy:
		return "复制"
	case actSave:
		return "保存"
	case actPrint:
		return "系统打印"
	case actPrivacy:
		return "智能隐私打码"
	case actSticker:
		return stickers[it.sticker].name
	case actPin:
		return "贴图"
	case actRecognize:
		return "图片内容理解"
	case actScroll:
		return "滚动长截图"
	case actClose:
		return "取消"
	case actDimensions:
		return "选区尺寸与比例"
	case actQuickSave:
		return "快捷保存到本地目录"
	case actDash:
		return "实线 / 虚线"
	case actOpacity:
		return fmt.Sprintf("不透明度 %d%%", int(it.size))
	case actApplyProject:
		return "应用编辑"
	case actQuickAccess:
		return "在快捷浮层打开"
	case actRoundedCapture:
		return "圆角截图"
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
		return "马赛克块大小 / 模糊强度"
	case actMosaicShape:
		return it.shape.label() + "马赛克"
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
	case actPrint:
		return iconPrint
	case actPrivacy:
		return iconPrivacy
	case actQuickSave:
		return iconSparkles
	case actQuickAccess:
		return iconSparkles
	case actApplyProject:
		return iconSave
	case actRoundedCapture:
		return iconRounded
	case actDimensions:
		return iconDimensions
	case actPin:
		return iconPin
	case actRecognize:
		return iconRecognize
	case actScroll:
		return iconScroll
	case actClose:
		return iconClose
	case actSnap:
		return iconSnap
	}
	return iconSparkles
}

// palette is the colors the toolbar offers.
var palette = [...]ui.Color{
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
var strokeWidths = [...]float32{2, 4, 6}

// fontSizes are the text sizes the toolbar offers.
var fontSizes = [...]float32{14, 20, 28}

// mosaicBlocks are the block sizes a mosaic offers, in pixels.
var mosaicBlocks = [...]int{8, 14, 24}

// cornerRadii are the corners a rectangle offers: sharp, and rounded.
var cornerRadii = [...]float32{0, 14}

// toolRow lists the tools in the order the toolbar shows them.
var toolRow = [...]tool{toolSelect, toolRect, toolEllipse, toolArrow, toolLine, toolPolyline, toolPen, toolMarker, toolText, toolMosaic, toolBlur, toolLens, toolNumber, toolEraser, toolSticker, toolWatermark, toolRepair, toolRedact}

type toolbarLayout struct {
	panel   box
	options box
	items   []tbItem
	seps    []box
	row2    bool
	hover   int
}

const (
	tbButton = 28
	tbGap    = 2
	tbPad    = 6
	tbGroup  = 8
	tbMargin = 8
	tbOffset = 9
	tbRadius = 11
)

type toolbarRows struct {
	layout                *toolbarLayout
	x, y, maxWidth, width float32
}

func (rows *toolbarRows) group(items ...tbItem) {
	if len(items) == 0 {
		return
	}
	width := float32((len(items) - 1) * tbGap)
	for _, item := range items {
		width += item.b.W
	}
	if rows.x > tbPad {
		if rows.x+tbGroup+width > rows.maxWidth {
			rows.newRow()
		} else {
			rows.layout.seps = append(rows.layout.seps, box{X: rows.x + 2, Y: rows.y + 5, W: 1, H: tbButton - 10})
			rows.x += tbGroup
		}
	}
	for _, item := range items {
		item.b.W = min(item.b.W, rows.maxWidth-tbPad)
		if rows.x+item.b.W > rows.maxWidth {
			rows.newRow()
		}
		item.b.X, item.b.Y, item.b.H = rows.x, rows.y, tbButton
		rows.layout.items = append(rows.layout.items, item)
		rows.width = max(rows.width, item.b.maxX()+tbPad)
		rows.x += item.b.W + tbGap
	}
}

func (rows *toolbarRows) newRow() {
	rows.x = tbPad
	rows.y += tbButton + tbGap
}

func toolbarAction(action tbAction, enabled bool) tbItem {
	width := float32(tbButton)
	if action == actCopy {
		width = 64
	}
	return tbItem{b: box{W: width}, action: action, enabled: enabled}
}

func (shape mosaicShape) label() string {
	if shape == mosaicBrush {
		return "刷子"
	}
	return "选框"
}

// layoutToolbar computes the toolbar of an overlay: which buttons it has,
// and where, from the part of the selection its window shows and the tool
// in effect.
func (o *overlay) layoutToolbar() toolbarLayout {
	area := o.area()
	if area.W <= 2*(tbMargin+tbPad) || area.H <= 2*tbMargin {
		return toolbarLayout{}
	}
	sel := o.toViewBox(o.sel).intersected(area)
	if sel.empty() {
		sel = box{X: area.W / 2, Y: area.H / 2, W: 1, H: 1}
	}
	out := toolbarLayout{items: make([]tbItem, 0, 32), seps: make([]box, 0, 6), hover: -1}
	rows := toolbarRows{layout: &out, x: tbPad, y: tbPad, maxWidth: area.W - 2*tbMargin - tbPad}
	var tools [len(toolRow)]tbItem
	redacted := hasRedaction(o.annots.list)
	for index, kind := range toolRow {
		tools[index] = tbItem{b: box{W: tbButton}, action: actTool, tool: kind, active: o.tool == kind, enabled: !redacted || kind == toolSelect || kind == toolRedact}
	}
	rows.group(tools[:]...)
	snap := toolbarAction(actSnap, true)
	snap.active = o.snap
	rows.group(toolbarAction(actUndo, o.annots.canUndo()), toolbarAction(actRedo, o.annots.canRedo()), snap)
	rows.group(toolbarAction(actPrivacy, true))
	if o.sess.pinned != nil {
		rows.group(toolbarAction(actApplyProject, true), toolbarAction(actPrint, true))
	} else {
		if o.sess.project == nil {
			rows.group(toolbarAction(actDimensions, !redacted), toolbarAction(actScroll, !redacted), toolbarAction(actQuickAccess, true))
		}
		round := toolbarAction(actRoundedCapture, !redacted)
		round.active = o.sess.rounded
		rows.group(toolbarAction(actRecognize, true), toolbarAction(actPin, true), toolbarAction(actSave, true), toolbarAction(actQuickSave, true), toolbarAction(actPrint, true), round, toolbarAction(actCopy, true))
	}
	rows.group(toolbarAction(actClose, true))
	mainHeight := rows.y + tbButton + tbPad
	mainItems, mainSeps := len(out.items), len(out.seps)
	style, selected := o.currentStyle()
	out.row2 = style.tool.drawable() && style.tool != toolRepair
	if out.row2 {
		rows.maxWidth = min(rows.maxWidth, rows.width-tbPad)
		rows.x, rows.y = tbPad, mainHeight+tbPad
		o.layoutToolOptions(&rows, style, selected >= 0)
	}
	width, height := rows.width, rows.y+tbButton+tbPad
	if height > area.H-2*tbMargin {
		return toolbarLayout{}
	}
	px := max(tbMargin, min(sel.maxX()-width, area.W-width-tbMargin))
	mainY := sel.maxY() + tbOffset
	below := mainY+mainHeight <= area.H-tbMargin
	if !below {
		mainY = sel.Y - mainHeight - tbOffset
		if mainY < tbMargin {
			mainY = min(sel.maxY()-mainHeight-tbOffset, area.H-mainHeight-tbMargin)
		}
	}
	mainY = max(mainY, tbMargin)
	py := mainY
	if out.row2 {
		optionsHeight := height - mainHeight
		above := !below && mainY-optionsHeight >= tbMargin || mainY+height > area.H-tbMargin
		if above {
			py = mainY - optionsHeight
			for index := range out.items {
				if index < mainItems {
					out.items[index].b.Y += optionsHeight
				} else {
					out.items[index].b.Y -= mainHeight
				}
			}
			for index := range out.seps {
				if index < mainSeps {
					out.seps[index].Y += optionsHeight
				} else {
					out.seps[index].Y -= mainHeight
				}
			}
			out.options = box{X: 1, Y: 1, W: width - 2, H: optionsHeight - 1}
		} else {
			out.options = box{X: 1, Y: mainHeight, W: width - 2, H: optionsHeight - 1}
		}
	}
	py = min(max(py, tbMargin), area.H-height-tbMargin)
	out.panel = box{X: px, Y: py, W: width, H: height}
	out.options = out.options.shifted(px, py)
	for index := range out.items {
		out.items[index].b = out.items[index].b.shifted(px, py)
	}
	for index := range out.seps {
		out.seps[index] = out.seps[index].shifted(px, py)
	}
	if o.ptrKnown {
		out.hover = out.hit(o.ptr)
	}
	return out
}

func (o *overlay) layoutToolOptions(rows *toolbarRows, style markStyle, editing bool) {
	if style.tool == toolMosaic && !editing {
		rows.group(
			tbItem{b: box{W: 42}, action: actMosaicShape, shape: mosaicBox, active: style.shape == mosaicBox, enabled: true},
			tbItem{b: box{W: 42}, action: actMosaicShape, shape: mosaicBrush, active: style.shape == mosaicBrush, enabled: true},
		)
	} else if style.tool != toolMosaic && style.tool != toolBlur {
		var colors [len(palette)]tbItem
		for index, swatch := range o.effectivePalette() {
			colors[index] = tbItem{b: box{W: 24}, action: actColor, swatch: swatch, enabled: true, active: sameColor(style.color, swatch)}
		}
		rows.group(colors[:]...)
		var opacities [4]tbItem
		for index, percent := range []float32{25, 50, 75, 100} {
			opacities[index] = tbItem{b: box{W: 36}, action: actOpacity, size: percent, enabled: true,
				active: style.color.A == uint8(round(percent*255/100))}
		}
		rows.group(opacities[:]...)
	}
	switch style.tool {
	case toolText, toolWatermark:
		var values [len(fontSizes)]tbItem
		for index, size := range fontSizes {
			values[index] = tbItem{b: box{W: tbButton}, action: actFont, size: size, enabled: true, active: style.font == size}
		}
		rows.group(values[:]...)
	case toolSticker:
		var assets [len(stickers)]tbItem
		for index := range assets {
			assets[index] = tbItem{b: box{W: tbButton}, action: actSticker, sticker: stickerID(index), active: int(style.sticker) == index, enabled: true}
		}
		rows.group(assets[:]...)
	case toolMosaic, toolBlur:
		var values [len(mosaicBlocks)]tbItem
		steps := mosaicBlocks
		if style.tool == toolBlur {
			steps = blurStrengths
		}
		for index, size := range steps {
			values[index] = tbItem{b: box{W: tbButton}, action: actMosaic, size: float32(size), enabled: true, active: style.block == size}
		}
		rows.group(values[:]...)
	default:
		var values [len(strokeWidths)]tbItem
		for index, width := range strokeWidths {
			values[index] = tbItem{b: box{W: tbButton}, action: actWidth, width: width, enabled: true, active: style.width == width}
		}
		rows.group(values[:]...)
	}
	if hasDash(style.tool) {
		button := toolbarAction(actDash, true)
		button.active = style.dashed
		rows.group(button)
	}
	if style.tool == toolRect {
		var corners [len(cornerRadii)]tbItem
		for index, radius := range cornerRadii {
			corners[index] = tbItem{b: box{W: tbButton}, action: actCorner, size: radius, enabled: true, active: style.corner == radius}
		}
		rows.group(corners[:]...)
	}
}

func (t toolbarLayout) hit(pointer pt) int {
	for index, item := range t.items {
		if item.b.contains(pointer) {
			return index
		}
	}
	return -1
}

// sameColor reports whether two colors are the same, ignoring alpha.
func sameColor(a, b ui.Color) bool {
	return a.R == b.R && a.G == b.G && a.B == b.B
}

func (o *overlay) paintToolbar(p *ui.Painter, r ui.Rect) {
	tb := o.tb
	p.Fill(ui.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: r.H}, ui.RGBA(0, 0, 0, 0.30), tbRadius)
	p.Fill(r, ui.RGB(31, 34, 42), tbRadius)
	if tb.row2 {
		options := tb.options.rect()
		p.Fill(options, ui.RGB(39, 43, 53), tbRadius-1)
	}
	p.Stroke(r, ui.RGBA(255, 255, 255, 0.17), tbRadius, 1)
	for _, sep := range tb.seps {
		p.Fill(sep.rect(), ui.RGBA(255, 255, 255, 0.14), 0)
	}
	for index, it := range tb.items {
		rr := it.b.rect()
		hot := index == tb.hover && it.enabled
		var bg ui.Color
		switch {
		case it.action == actCopy:
			bg = ui.RGB(31, 100, 214)
			if hot {
				bg = ui.RGB(43, 115, 235)
			}
		case hot && it.action == actClose:
			bg = ui.RGBA(255, 84, 96, 0.18)
		case it.active && it.action != actColor:
			bg = ui.RGB(51, 70, 96)
			if hot {
				bg = ui.RGB(60, 81, 109)
			}
		case hot:
			bg = ui.RGBA(255, 255, 255, 0.11)
		}
		if bg.A != 0 {
			p.Fill(rr, bg, 6)
		}
		ink := ui.RGB(225, 232, 243)
		if !it.enabled {
			ink = ui.RGB(116, 124, 140)
		} else if it.active {
			ink = ui.RGB(168, 207, 255)
		}
		switch it.action {
		case actTool:
			paintToolbarIcon(p, rr, toolIcon(it.tool), ink)
		case actCopy:
			ink = ui.RGB(255, 255, 255)
			if rr.W >= 60 {
				paintToolbarIcon(p, ui.Rect{X: rr.X + 5, Y: rr.Y, W: 24, H: rr.H}, iconCopy, ink)
				p.Text(rr.X+31, rr.Y+6, "复制", 12, ink)
			} else {
				paintToolbarIcon(p, rr, iconCopy, ink)
			}
		case actClose:
			if hot {
				ink = ui.RGB(255, 179, 187)
			}
			paintToolbarIcon(p, rr, iconClose, ink)
		case actUndo, actRedo, actSave, actQuickSave, actDimensions, actPin, actRecognize, actScroll, actSnap, actQuickAccess, actApplyProject, actRoundedCapture, actPrint, actPrivacy:
			paintToolbarIcon(p, rr, actionIcon(it.action), ink)
		case actSticker:
			paintToolbarIcon(p, rr, stickers[it.sticker].glyph, ink)
		case actCorner:
			glyph := iconSharp
			if it.size > 0 {
				glyph = iconRounded
			}
			paintToolbarIcon(p, rr, glyph, ink)
		case actColor:
			diameter := min(float32(14), rr.W-4)
			swatch := ui.Rect{X: rr.X + (rr.W-diameter)/2, Y: rr.Y + (rr.H-diameter)/2, W: diameter, H: diameter}
			p.Fill(swatch, it.swatch, diameter/2)
			p.Stroke(swatch, ui.RGBA(255, 255, 255, 0.25), diameter/2, 1)
			if it.active {
				p.Stroke(insetRect(swatch, -3), ui.RGB(240, 245, 255), diameter/2+3, 1.5)
			}
		case actWidth:
			p.Fill(ui.Rect{X: rr.X + 6, Y: rr.Y + (rr.H-it.width)/2, W: rr.W - 12, H: it.width}, ink, it.width/2)
		case actDash:
			for index := range 3 {
				p.Fill(ui.Rect{X: rr.X + 5 + float32(index)*7, Y: rr.Y + rr.H/2 - 1, W: 4, H: 2}, ink, 1)
			}
		case actFont, actMosaic, actMosaicShape, actOpacity:
			label := strconv.Itoa(int(it.size))
			if it.action == actMosaicShape {
				label = it.shape.label()
			} else if it.action == actOpacity {
				label += "%"
			}
			width, height := p.MeasureText(0, ui.Span{Text: label, Size: 12})
			p.Text(rr.X+(rr.W-width)/2, rr.Y+(rr.H-height)/2, label, 12, ink)
		}
	}
	if o.text == nil {
		o.paintTooltip(p, o.area())
	}
}

// insetRect shrinks a painter's rectangle by d on every side.
func insetRect(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: max(r.W-2*d, 0), H: max(r.H-2*d, 0)}
}

// toolbarInput handles clicks on the toolbar.
func (o *overlay) toolbarInput(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerMove:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown = pt{X: ev.X + o.tb.panel.X, Y: ev.Y + o.tb.panel.Y}, true
		o.precise = false
		return true
	case ui.InputPointerDown:
		if ev.Button == 0 {
			o.sess.activate(o)
			o.sess.pointing(o)
			o.ptr, o.ptrKnown = pt{X: ev.X + o.tb.panel.X, Y: ev.Y + o.tb.panel.Y}, true
			if index := o.tb.hit(o.ptr); index >= 0 {
				o.act(o.tb.items[index])
			}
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
	o.sess.axPick = nil
	defer o.sess.refresh(o)
	switch it.action {
	case actTool:
		o.useTool(it.tool)
		switch it.tool {
		case toolSticker:
			o.flash("选择贴纸图标后点按放置，或拖动设定大小")
		case toolWatermark:
			o.flash("点击放置文字水印 · " + o.sess.app.keys().keyHint("confirm-text") + " 确认")
		case toolRepair:
			o.flash("点按或框选要擦除的文字、条码或显著物体")
		case toolSelect, toolEraser:
		default:
			o.flash(it.tool.label() + "：在选区内拖动")
		}
	case actColor, actWidth, actFont, actMosaic, actMosaicShape, actCorner, actDash, actOpacity, actSticker:
		o.sess.applyStyle(it)
	case actDimensions:
		o.sess.openDimensions(o)
	case actQuickSave:
		o.sess.saveAndClose(true)
	case actQuickAccess:
		o.sess.quickAndClose()
	case actApplyProject:
		o.sess.applyProject("")
	case actRoundedCapture:
		o.sess.rounded = !o.sess.rounded
	case actSnap:
		o.snap = !o.snap
	case actUndo:
		o.undo(false)
	case actRedo:
		o.undo(true)
	case actCopy:
		o.copyAndClose()
	case actSave:
		o.saveAndClose()
	case actPrint:
		o.sess.printSelection()
	case actPrivacy:
		o.sess.assistImage(nil)
	case actPin:
		o.pinAndClose()
	case actRecognize:
		o.sess.understand()
	case actScroll:
		o.sess.beginScroll()
	case actClose:
		if o.sess.project != nil {
			o.sess.close()
		} else {
			o.sess.cancel(o)
		}
	}
}
