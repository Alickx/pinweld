package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// tbAction is what a toolbar button does.
type tbAction int

const (
	actTool tbAction = iota
	actColor
	actWidth
	actFont
	actFontFamily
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
	actDimensions
	actQuickSave
	actDash
	actOpacity
	actApplyProject
	actRoundedCapture
	actBeautify
	actSticker
	actPrivacy
	actScroll
	actInsertImage
	actFitBoard
	actWatermarkText
	actWatermarkToggle
	actMore
)

// tbItem is a button of the toolbar.
type tbItem struct {
	b      box
	id     toolbarID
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
	numeric numericKind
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
	if it.action == actBeautify {
		if it.active {
			label = "关闭截图美化"
		} else {
			label = "开启截图美化"
		}
	}
	if hint := keys.chord(id).format(true); hint != "" {
		label += "　" + hint
	}
	return label
}

var toolbarShortcuts = [actMore + 1]string{
	actUndo: "undo", actRedo: "redo", actCopy: "confirm", actSave: "save",
	actPrivacy: "privacy", actPin: "pin", actRecognize: "understand", actScroll: "scroll",
	actDimensions: "dimensions", actQuickSave: "quick-save", actApplyProject: "apply-project",
	actRoundedCapture: "rounded", actInsertImage: "", actFitBoard: "board-fit",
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
	case actPrivacy:
		return "一键隐私打码"
	case actSticker:
		return stickers[it.sticker].name
	case actPin:
		return "贴图"
	case actRecognize:
		return "图片内容理解"
	case actScroll:
		return "滚动长截图"
	case actDimensions:
		return "尺寸与比例"
	case actQuickSave:
		return "快速保存"
	case actDash:
		if it.active {
			return "改为实线"
		}
		return "改为虚线"
	case actOpacity:
		if it.numeric != numNone {
			return fmt.Sprintf("不透明度 %s · 拖动/滚轮调节，点击输入", numOpacity.spec().formatValue(it.size))
		}
		return fmt.Sprintf("不透明度 %d%%", int(it.size))
	case actApplyProject:
		return "完成编辑"
	case actInsertImage:
		return "插入图片"
	case actFitBoard:
		return "适应窗口"
	case actRoundedCapture:
		return "圆角截图"
	case actBeautify:
		return "截图美化"
	case actCorner:
		if it.size <= 0 {
			return "直角"
		}
		return "圆角"
	case actSnap:
		return "自动吸附"
	case actColor:
		return fmt.Sprintf("颜色 #%02X%02X%02X", it.swatch.R, it.swatch.G, it.swatch.B)
	case actWidth:
		if it.numeric != numNone {
			return fmt.Sprintf("线宽 %s · 拖动/滚轮调节，点击输入", numWidth.spec().formatValue(it.width))
		}
		return "线宽"
	case actFont:
		if it.numeric != numNone {
			return fmt.Sprintf("字号 %s · 拖动/滚轮调节，点击输入", numFont.spec().formatValue(it.size))
		}
		return "字号"
	case actFontFamily:
		return "文字字体"
	case actMosaic:
		if it.numeric == numBlur || it.tool == toolBlur {
			if it.numeric != numNone {
				return fmt.Sprintf("模糊强度 %s · 拖动/滚轮调节，点击输入", numBlur.spec().formatValue(it.size))
			}
			return "模糊强度"
		}
		if it.numeric != numNone {
			return fmt.Sprintf("马赛克粒度 %s · 拖动/滚轮调节，点击输入", numMosaic.spec().formatValue(it.size))
		}
		return "马赛克粒度"
	case actMosaicShape:
		return it.shape.label() + "马赛克"
	case actWatermarkToggle:
		if it.active {
			return "关闭本次水印（保留文字）"
		}
		return "开启文字水印"
	case actMore:
		return "更多"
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
	case actPrivacy:
		return iconPrivacy
	case actQuickSave:
		return iconFolderDown
	case actApplyProject:
		return iconCheckCheck
	case actRoundedCapture:
		return iconRounded
	case actBeautify:
		return iconImageSparkles
	case actDimensions:
		return iconDimensions
	case actPin:
		return iconPin
	case actRecognize:
		return iconRecognize
	case actScroll:
		return iconScroll
	case actSnap:
		return iconSnap
	case actInsertImage:
		return iconImage
	case actFitBoard:
		return iconMaximize
	case actMore:
		return iconEllipsis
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
	drawer  box
	items   []tbItem
	seps    []box
	row2    bool
	more    bool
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

func (o *overlay) toolbarEntryItem(entry toolbarEntry, redacted bool) tbItem {
	if entry.action == actTool {
		return tbItem{
			b:       box{W: tbButton},
			id:      entry.id,
			action:  actTool,
			tool:    entry.tool,
			active:  o.tool == entry.tool,
			enabled: true,
		}
	}
	enabled := true
	active := false
	switch entry.action {
	case actUndo:
		enabled = o.sess.editingText() == nil && o.annots.canUndo()
	case actRedo:
		enabled = o.sess.editingText() == nil && o.annots.canRedo()
	case actSnap:
		active = o.snap
	case actDimensions, actScroll:
		enabled = !redacted
	case actRoundedCapture:
		enabled = !redacted
		active = o.sess.rounded
	case actBeautify:
		enabled = o.sess.project == nil || !o.sess.project.beautified
		active = enabled && o.sess.beautify
	}
	item := toolbarAction(entry.action, enabled)
	item.id = entry.id
	item.active = active
	return item
}

func appendGroupedItems(rows *toolbarRows, items []tbItem, groups []toolbarGroup) {
	start := 0
	for start < len(items) {
		end := start + 1
		for end < len(items) && groups[end] == groups[start] {
			end++
		}
		rows.group(items[start:end]...)
		start = end
	}
}

func (shape mosaicShape) label() string {
	if shape == mosaicBrush {
		return "刷子"
	}
	return "选框"
}

func (o *overlay) showToolbar() bool {
	s := o.sess
	// A board's toolbar is its fixed bar: it stays while a mark is drawn,
	// moved or typed in, instead of coming and going with the gesture.
	if s.whiteboard && s.project != nil {
		return s.replay == nil && s.dimensions == nil && s.active == o
	}
	if s.replay != nil || s.dimensions != nil || s.blurBusy || !s.hasSel {
		return false
	}
	if s.textBoxGesture() || s.editingText() != nil {
		return s.active == o
	}
	if s.mode != modeIdle {
		return false
	}
	host := s.toolbarHost()
	if mark, _, index := s.textBoxForEditing(); index >= 0 && s.project == nil {
		bounds := geometryBounds(mark)
		most := float32(0)
		for _, candidate := range s.overlays {
			if candidate.shot == nil || candidate.win == nil {
				continue
			}
			visible := candidate.viewArea().intersected(bounds)
			size := visible.W * visible.H
			if size > most || size > 0 && size == most && candidate == s.active {
				host, most = candidate, size
			}
		}
	}
	return host == o
}

func (s *session) textBoxGesture() bool {
	return s.textResize != nil || s.mode == modeDraw && s.cur != nil && s.cur.tool == toolText
}

func (o *overlay) toolbarTextBounds() box {
	if edit := o.sess.editingText(); edit != nil {
		return o.textEditorBounds(edit).grow(textGripHitSize / 2)
	}
	if o.mode == modeDraw && o.cur != nil && o.cur.tool == toolText {
		return o.toViewBox(geometryBounds(*o.cur)).grow(textGripHitSize / 2)
	}
	if mark, _, index := o.sess.textBoxForEditing(); index >= 0 {
		return o.toViewBox(geometryBounds(mark).union(mark.bounds())).grow(textGripHitSize / 2)
	}
	return box{}
}

func avoidToolbarOverlap(panel, area, text box) box {
	if !panel.covers(text) {
		return panel
	}
	// Try each side of the text while keeping the panel in the window.
	// If there is no clear side, cover the smallest part of the text.
	candidates := [...]box{
		panel.shifted(0, text.Y-panel.maxY()),
		panel.shifted(0, text.maxY()-panel.Y),
		panel.shifted(text.X-panel.maxX(), 0),
		panel.shifted(text.maxX()-panel.X, 0),
	}
	best := panel
	overlap := panel.intersected(text)
	leastOverlap, shortestMove := overlap.W*overlap.H, float32(0)
	for _, candidate := range candidates {
		candidate = candidate.clamp(area)
		clipped := candidate.intersected(text)
		coverage := clipped.W * clipped.H
		move := abs(candidate.X-panel.X) + abs(candidate.Y-panel.Y)
		if coverage < leastOverlap || coverage == leastOverlap && move < shortestMove {
			best, leastOverlap, shortestMove = candidate, coverage, move
		}
	}
	return best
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
	redacted := hasRedaction(o.annots.list)
	ctx := toolbarContext{
		pinned:     o.sess.pinned != nil,
		project:    o.sess.project != nil,
		whiteboard: o.sess.whiteboard,
	}
	var ordered []toolbarID
	if o.sess != nil && o.sess.app != nil {
		ordered = o.sess.app.prefs.toolbarOrder()
	} else {
		ordered = toolbarOrder(nil)
	}
	chosen := make(map[toolbarID]bool, len(ordered))
	for _, id := range ordered {
		chosen[id] = true
	}
	style, selected := o.sess.currentStyle()
	forced := make(map[toolbarID]bool, 4)
	if o.tool != toolSelect {
		if id := toolbarToolID(o.tool); id != "" {
			forced[id] = true
		}
	}
	if selected >= 0 && style.tool != toolSelect {
		if id := toolbarToolID(style.tool); id != "" {
			forced[id] = true
		}
	}
	if o.watermarkOn && o.watermark.active() {
		forced[tbiWatermark] = true
	}
	if ctx.whiteboard {
		// A board's own actions are not part of the user's capture toolbar:
		// they come with the board and leave with it.
		forced[tbiInsertImage], forced[tbiFitBoard] = true, true
	}

	mainList := make([]tbItem, 0, len(toolbarCatalog)+1)
	mainGroups := make([]toolbarGroup, 0, len(toolbarCatalog)+1)
	drawerList := make([]tbItem, 0, len(toolbarCatalog))
	drawerGroups := make([]toolbarGroup, 0, len(toolbarCatalog))

	// Collect hidden drawer entries in canonical catalog order, and forced entries not already in main order.
	var forcedExtra []toolbarEntry
	for index := range toolbarCatalog {
		entry := toolbarCatalog[index]
		if !entry.available(ctx) || chosen[entry.id] {
			continue
		}
		if forced[entry.id] {
			forcedExtra = append(forcedExtra, entry)
		} else if entry.settings {
			drawerList = append(drawerList, o.toolbarEntryItem(entry, redacted))
			drawerGroups = append(drawerGroups, entry.group)
		}
	}

	// Build main row following the user's configured order.
	// The More drawer sits just left of the terminal copy (or apply)
	// button, so the primary action lands under the pointer that ended
	// the drag.
	applyEntry, _ := toolbarEntryByID(tbiApply)
	for _, id := range ordered {
		entry, ok := toolbarEntryByID(id)
		if !ok {
			continue
		}
		if id == tbiCopy {
			for _, extra := range forcedExtra {
				mainList = append(mainList, o.toolbarEntryItem(extra, redacted))
				mainGroups = append(mainGroups, extra.group)
			}
			if len(drawerList) > 0 {
				moreItem := toolbarAction(actMore, true)
				moreItem.active = o.moreOpen
				mainList = append(mainList, moreItem)
				mainGroups = append(mainGroups, tbGroupPrimary)
			}
			if ctx.pinned {
				mainList = append(mainList, o.toolbarEntryItem(applyEntry, redacted))
				mainGroups = append(mainGroups, tbGroupPrimary)
				continue
			}
		}
		if !entry.available(ctx) {
			continue
		}
		mainList = append(mainList, o.toolbarEntryItem(entry, redacted))
		mainGroups = append(mainGroups, entry.group)
	}

	wantOptions := style.tool.drawable() && style.tool != toolRepair
	wantDrawer := o.moreOpen && len(drawerList) > 0

	build := func(includeOptions, includeDrawer, fontOnly bool) (toolbarLayout, float32, float32, float32, int, int, int, int) {
		out := toolbarLayout{items: make([]tbItem, 0, len(mainList)+len(drawerList)+16), seps: make([]box, 0, 10), hover: -1}
		rows := toolbarRows{layout: &out, x: tbPad, y: tbPad, maxWidth: area.W - 2*tbMargin - tbPad}
		appendGroupedItems(&rows, mainList, mainGroups)
		mainWidth := rows.width
		mainHeight := rows.y + tbButton + tbPad
		mainItems, mainSeps := len(out.items), len(out.seps)

		var optionsHeight float32
		if includeOptions {
			out.row2 = true
			rows.maxWidth = min(rows.maxWidth, mainWidth-tbPad)
			rows.x, rows.y = tbPad, mainHeight+tbPad
			o.layoutToolOptions(&rows, style, selected, fontOnly)
			optionsHeight = rows.y + tbButton + tbPad - mainHeight
		}
		drawerStartItems, drawerStartSeps := len(out.items), len(out.seps)

		var drawerHeight float32
		if includeDrawer {
			out.more = true
			rows.maxWidth = min(rows.maxWidth, mainWidth-tbPad)
			rows.x, rows.y = tbPad, mainHeight+optionsHeight+tbPad
			appendGroupedItems(&rows, drawerList, drawerGroups)
			drawerHeight = rows.y + tbButton + tbPad - mainHeight - optionsHeight
		}
		return out, mainWidth, mainHeight, optionsHeight + drawerHeight, mainItems, mainSeps, drawerStartItems, drawerStartSeps
	}

	out, width, mainHeight, extraHeight, mainItems, mainSeps, drawerStartItems, drawerStartSeps := build(wantOptions, wantDrawer, false)
	maxHeight := area.H - 2*tbMargin
	if mainHeight+extraHeight > maxHeight && wantDrawer && wantOptions && style.tool != toolText && style.tool != toolWatermark {
		out, width, mainHeight, extraHeight, mainItems, mainSeps, drawerStartItems, drawerStartSeps = build(false, true, false)
	}
	if mainHeight+extraHeight > maxHeight && wantDrawer {
		out, width, mainHeight, extraHeight, mainItems, mainSeps, drawerStartItems, drawerStartSeps = build(wantOptions, false, false)
	}
	if mainHeight+extraHeight > maxHeight && style.tool == toolText {
		out, width, mainHeight, extraHeight, mainItems, mainSeps, drawerStartItems, drawerStartSeps = build(true, false, true)
	}
	height := mainHeight + extraHeight
	if height > maxHeight {
		return toolbarLayout{}
	}

	var optionsHeight, drawerHeight float32
	if out.row2 {
		if out.more {
			// Compute optionsHeight from the first drawer item's top minus tbPad.
			optionsHeight = out.items[drawerStartItems].b.Y - tbPad - mainHeight
			drawerHeight = extraHeight - optionsHeight
		} else {
			optionsHeight = extraHeight
		}
	} else if out.more {
		drawerHeight = extraHeight
	}

	var panel box
	if o.sess.whiteboard {
		// A board's toolbar is a fixed bar at the top of the window, as a
		// drawing app's is: always in the same place, clear of the picture
		// below the space the board keeps for it.
		panel = box{X: max(tbMargin, (area.W-width)/2), Y: tbMargin, W: width, H: height}
		if out.row2 {
			out.options = box{X: 1, Y: mainHeight, W: width - 2, H: optionsHeight - 1}
		}
		if out.more {
			out.drawer = box{X: 1, Y: mainHeight + optionsHeight, W: width - 2, H: drawerHeight - 1}
		}
	} else {
		// Hang the panel so its last main button — copy, or apply while
		// editing a pin — lands under the corner that ended the drag: the
		// click that follows the release then hits the primary action
		// without moving.
		under := sel.maxX() - width
		if mainItems > 0 {
			under = sel.maxX() - out.items[mainItems-1].b.center().X
		}
		px := max(tbMargin, min(under, area.W-width-tbMargin))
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
		if extraHeight > 0 {
			above := !below && mainY-extraHeight >= tbMargin || mainY+height > area.H-tbMargin
			if above {
				py = mainY - extraHeight
				for index := range out.items {
					switch {
					case index < mainItems:
						out.items[index].b.Y += extraHeight
					case index < drawerStartItems:
						out.items[index].b.Y += drawerHeight - mainHeight
					default:
						out.items[index].b.Y -= mainHeight + optionsHeight
					}
				}
				for index := range out.seps {
					switch {
					case index < mainSeps:
						out.seps[index].Y += extraHeight
					case index < drawerStartSeps:
						out.seps[index].Y += drawerHeight - mainHeight
					default:
						out.seps[index].Y -= mainHeight + optionsHeight
					}
				}
				if out.more {
					out.drawer = box{X: 1, Y: 1, W: width - 2, H: drawerHeight - 1}
				}
				if out.row2 {
					out.options = box{X: 1, Y: drawerHeight + 1, W: width - 2, H: optionsHeight - 1}
				}
			} else {
				if out.row2 {
					out.options = box{X: 1, Y: mainHeight, W: width - 2, H: optionsHeight - 1}
				}
				if out.more {
					out.drawer = box{X: 1, Y: mainHeight + optionsHeight, W: width - 2, H: drawerHeight - 1}
				}
			}
		}
		py = min(max(py, tbMargin), area.H-height-tbMargin)
		panel = box{X: px, Y: py, W: width, H: height}
		allowed := area.inset(tbMargin)
		textBounds := o.toolbarTextBounds()
		panel = avoidToolbarOverlap(panel, allowed, textBounds)
		if drag := o.sess.numDrag; !textBounds.empty() && drag != nil && drag.owner == o {
			// Live previews can change the text bounds while the pointer is
			// down. Keep the slider where the drag started until release.
			for _, item := range out.items {
				if item.numeric == drag.target.kind {
					panel.X = drag.rects.trackHit.X - item.b.X
					panel.Y = drag.rects.trackHit.Y - item.b.Y
					panel = panel.clamp(allowed)
					break
				}
			}
		}
	}
	out.panel = panel
	px, py := panel.X, panel.Y
	if out.row2 {
		out.options = out.options.shifted(px, py)
	}
	if out.more {
		out.drawer = out.drawer.shifted(px, py)
	}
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

func (o *overlay) layoutToolOptions(rows *toolbarRows, style markStyle, selected int, fontOnly bool) {
	sliderWidth := func() float32 {
		avail := rows.maxWidth - tbPad
		if avail >= numItemDefaultW {
			return numItemDefaultW
		}
		return max(min(avail, numItemDefaultW), min(avail, numItemMinW))
	}

	if style.tool == toolWatermark {
		available := rows.maxWidth - tbPad - tbButton - tbGap
		inputW := min(float32(168), max(float32(108), available))
		rows.group(
			tbItem{b: box{W: inputW}, action: actWatermarkText, enabled: true},
			tbItem{b: box{W: tbButton}, action: actWatermarkToggle, active: o.watermarkOn, enabled: true},
		)
	}
	if style.tool == toolMosaic && selected < 0 {
		rows.group(
			tbItem{b: box{W: 42}, action: actMosaicShape, shape: mosaicBox, active: style.shape == mosaicBox, enabled: true},
			tbItem{b: box{W: 42}, action: actMosaicShape, shape: mosaicBrush, active: style.shape == mosaicBrush, enabled: true},
		)
	} else if hasColorOptions(style.tool) && !fontOnly {
		var colors [len(palette)]tbItem
		for index, swatch := range o.effectivePalette() {
			colors[index] = tbItem{b: box{W: 24}, action: actColor, swatch: swatch, enabled: true, active: sameColor(style.color, swatch)}
		}
		rows.group(colors[:]...)
		opacityVal := o.sess.numericDisplayValue(numOpacity, style, selected)
		rows.group(tbItem{
			b:       box{W: sliderWidth()},
			action:  actOpacity,
			numeric: numOpacity,
			size:    opacityVal,
			enabled: true,
		})
	}
	switch {
	case style.tool.textTool():
		fontVal := o.sess.numericDisplayValue(numFont, style, selected)
		fontSize := tbItem{
			b:       box{W: sliderWidth()},
			action:  actFont,
			numeric: numFont,
			size:    fontVal,
			enabled: true,
		}
		const minFamilyWidth = 106
		available := rows.maxWidth - tbPad - tbGap
		fontSize.b.W = min(fontSize.b.W, max(numItemMinW, available-minFamilyWidth))
		familyWidth := min(float32(136), max(minFamilyWidth, available-fontSize.b.W))
		rows.group(fontSize, tbItem{b: box{W: familyWidth}, action: actFontFamily, enabled: true})
	case style.tool == toolSticker:
		var assets [len(stickers)]tbItem
		for index := range assets {
			assets[index] = tbItem{b: box{W: tbButton}, action: actSticker, sticker: stickerID(index), active: int(style.sticker) == index, enabled: true}
		}
		rows.group(assets[:]...)
	case style.tool == toolMosaic:
		blockVal := o.sess.numericDisplayValue(numMosaic, style, selected)
		rows.group(tbItem{
			b:       box{W: sliderWidth()},
			action:  actMosaic,
			tool:    toolMosaic,
			numeric: numMosaic,
			size:    blockVal,
			enabled: true,
		})
	case style.tool == toolBlur:
		blurVal := o.sess.numericDisplayValue(numBlur, style, selected)
		rows.group(tbItem{
			b:       box{W: sliderWidth()},
			action:  actMosaic,
			tool:    toolBlur,
			numeric: numBlur,
			size:    blurVal,
			enabled: true,
		})
	case hasStrokeWidth(style.tool):
		widthVal := o.sess.numericDisplayValue(numWidth, style, selected)
		rows.group(tbItem{
			b:       box{W: sliderWidth()},
			action:  actWidth,
			numeric: numWidth,
			width:   widthVal,
			enabled: true,
		})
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
	if tb.more {
		drawer := tb.drawer.rect()
		p.Fill(drawer, ui.RGB(39, 43, 53), tbRadius-1)
	}
	p.Stroke(r, ui.RGBA(255, 255, 255, 0.17), tbRadius, 1)
	for _, sep := range tb.seps {
		p.Fill(sep.rect(), ui.RGBA(255, 255, 255, 0.14), 0)
	}
	for index, it := range tb.items {
		if it.action == actWatermarkText || it.action == actFontFamily {
			continue
		}
		if it.numeric != numNone {
			o.paintNumericItem(p, it, index)
			continue
		}
		rr := it.b.rect()
		hot := index == tb.hover && it.enabled
		var bg ui.Color
		switch {
		case it.action == actCopy || it.action == actApplyProject:
			bg = ui.RGB(31, 100, 214)
			if hot {
				bg = ui.RGB(43, 115, 235)
			}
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
		} else if it.action == actApplyProject {
			ink = ui.RGB(255, 255, 255)
		} else if it.active {
			ink = ui.RGB(168, 207, 255)
		}
		switch it.action {
		case actTool:
			paintToolbarIcon(p, rr, toolIcon(it.tool), ink)
			if it.tool == toolWatermark && o.watermarkOn && o.watermark.active() && !it.active {
				p.Fill(ui.Rect{X: rr.X + rr.W - 7, Y: rr.Y + 4, W: 4, H: 4}, ui.RGB(74, 154, 255), 2)
			}
		case actWatermarkToggle:
			glyph := iconCheck
			if it.active {
				glyph = iconClose
			}
			paintToolbarIcon(p, rr, glyph, ink)
		case actCopy:
			ink = ui.RGB(255, 255, 255)
			if rr.W >= 60 {
				paintToolbarIcon(p, ui.Rect{X: rr.X + 5, Y: rr.Y, W: 24, H: rr.H}, iconCopy, ink)
				p.Text(rr.X+31, rr.Y+6, "复制", 12, ink)
			} else {
				paintToolbarIcon(p, rr, iconCopy, ink)
			}
		case actUndo, actRedo, actSave, actQuickSave, actDimensions, actPin, actRecognize, actScroll, actSnap, actApplyProject, actRoundedCapture, actBeautify, actPrivacy, actInsertImage, actFitBoard, actMore:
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
}

// insetRect shrinks a painter's rectangle by d on every side.
func insetRect(r ui.Rect, d float32) ui.Rect {
	return ui.Rect{X: r.X + d, Y: r.Y + d, W: max(r.W-2*d, 0), H: max(r.H-2*d, 0)}
}

// toolbarInput handles clicks, slider drags, and wheel scrolls on the toolbar.
func (o *overlay) toolbarInput(ev ui.InputEvent) bool {
	p := pt{X: ev.X + o.tb.panel.X, Y: ev.Y + o.tb.panel.Y}
	if o.sess.textBoxGesture() {
		switch ev.Kind {
		case ui.InputPointerMove, ui.InputPointerUp:
			ev.X, ev.Y = p.X, p.Y
			return o.input(ev)
		}
		return true
	}
	switch ev.Kind {
	case ui.InputPointerMove:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = p, true, ev.Mods
		o.precise = false
		if o.sess.numDrag != nil {
			o.sess.updateNumericDrag(o, p.X, ev.Mods)
			return true
		}
		if o.sess.numScroll != nil && !o.sess.numScroll.pendingApply {
			idx := o.tb.hit(p)
			if idx < 0 || o.tb.items[idx].numericKind() != o.sess.numScroll.target.kind {
				o.sess.numScroll.remainder = 0
			}
		}
		return true
	case ui.InputPointerDown:
		if ev.Button == 0 {
			o.sess.activate(o)
			o.sess.pointing(o)
			o.ptr, o.ptrKnown, o.mods = p, true, ev.Mods
			index := o.tb.hit(p)
			if o.sess.numEdit != nil {
				// Clicking anywhere on the toolbar outside the active TextInput
				// finishes the edit after TextInput syncs any pending keystrokes.
				edit := o.sess.numEdit
				edit.closeIntent = closeCommit
				if index >= 0 {
					it := o.tb.items[index]
					if it.numeric == numNone {
						copyItem := it
						edit.afterAction = &copyItem
					} else {
						// Clicking another numeric readout or track while editing:
						// settle current edit cleanly first.
						rects := numericItemRects(it.b)
						if rects.readout.contains(p) && it.numericKind() != edit.target.kind {
							copyItem := it
							edit.afterAction = &copyItem
						}
					}
				}
				o.sess.refresh(o)
				return true
			}
			if index >= 0 {
				it := o.tb.items[index]
				if it.numeric != numNone {
					if !it.enabled {
						return true
					}
					rects := numericItemRects(it.b)
					if rects.readout.contains(p) {
						o.sess.openNumericEdit(o, it)
					} else {
						o.sess.startNumericDrag(o, it, p, ev.Mods)
					}
					return true
				}
				o.act(it)
			}
		}
		return true
	case ui.InputPointerUp:
		if o.sess.numDrag != nil {
			o.ptr, o.ptrKnown, o.mods = p, true, ev.Mods
			o.sess.finishNumericDrag(o, p.X, ev.Mods, ev.Canceled)
		}
		return true
	case ui.InputScroll:
		o.ptr, o.ptrKnown = p, true
		if index := o.tb.hit(p); index >= 0 && o.tb.items[index].numeric != numNone && o.tb.items[index].enabled {
			return o.sess.handleNumericScroll(o, o.tb.items[index], ev)
		}
		return true
	}
	return false
}

// act runs a toolbar button.
func (o *overlay) act(it tbItem) {
	if !it.enabled || o.sess.textBoxGesture() {
		return
	}
	o.sess.flushPendingNumericScroll()
	if o.sess.editingText() != nil {
		switch it.action {
		case actColor, actOpacity, actFont, actFontFamily, actMore, actSnap:
		case actUndo, actRedo:
			return
		default:
			if it.action != actTool || it.tool != toolText || o.tool != toolText {
				o.queueTextToolbarAction(it)
			}
			return
		}
	}
	if it.numeric != numNone {
		o.sess.openNumericEdit(o, it)
		return
	}
	if it.action == actMore {
		o.moreOpen = !o.moreOpen
		o.sess.refresh(nil)
		return
	}
	o.moreOpen = false
	defer o.sess.refresh(o)
	switch it.action {
	case actTool:
		o.useTool(it.tool)
		if msg := o.sess.toolHint(it.tool, true); msg != "" {
			o.flash(msg)
		}
	case actColor, actWidth, actFont, actMosaic, actMosaicShape, actCorner, actDash, actOpacity, actSticker:
		o.sess.applyStyle(it)
	case actWatermarkText:
		// Handled by the mounted inline TextInput.
	case actWatermarkToggle:
		o.watermarkOn = !o.watermarkOn
		if !o.watermarkOn {
			o.blurWatermarkInput()
			o.flash("已关闭本次文字水印")
		} else if strings.TrimSpace(o.watermark.Text) == "" {
			o.wantWatermarkFocus = true
		} else {
			o.flash("已开启文字水印")
		}
	case actDimensions:
		o.sess.openDimensions(o)
	case actQuickSave:
		if o.sess.whiteboard {
			o.sess.saveBoard(true)
		} else {
			o.sess.saveAndClose(true)
		}
	case actApplyProject:
		o.sess.applyProject("")
	case actRoundedCapture:
		o.sess.rounded = !o.sess.rounded
	case actBeautify:
		o.sess.beautify = !o.sess.beautify
		if o.sess.beautify {
			o.flash("已开启截图美化 · 仅作用于本次复制与保存")
		} else {
			o.flash("已关闭截图美化")
		}
	case actSnap:
		o.snap = !o.snap
	case actUndo:
		o.undo(false)
	case actRedo:
		o.undo(true)
	case actCopy:
		if o.sess.whiteboard {
			// The board's primary button copies the board and keeps it,
			// where the capture's closes the capture.
			o.sess.copyBoardImage()
		} else {
			o.copyAndClose()
		}
	case actSave:
		if o.sess.whiteboard {
			o.sess.saveBoard(false)
		} else {
			o.saveAndClose()
		}
	case actPrivacy:
		o.sess.assistImage(nil)
	case actPin:
		if o.sess.whiteboard {
			o.sess.pinBoard()
		} else {
			o.pinAndClose()
		}
	case actRecognize:
		o.sess.understand()
	case actScroll:
		o.sess.beginScroll()
	case actInsertImage:
		o.sess.chooseBoardImage()
	case actFitBoard:
		o.sess.fitBoard()
	}
}
