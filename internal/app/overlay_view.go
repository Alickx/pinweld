package app

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// view builds the window of an overlay: the frozen picture with everything
// on it, the toolbar over that, and the text being typed.
func (o *overlay) view(c *ui.Context) {
	if !o.ready {
		o.measure()
	}
	win := o.win
	o.finishQueuedText()
	if win != nil && o.win != win {
		return
	}
	if sc := o.sess.numScroll; sc != nil && sc.pendingApply && sc.owner == o {
		now := c.Now()
		if !now.Before(sc.applyAt) {
			o.sess.flushPendingNumericScroll()
		} else {
			c.After(sc.applyAt.Sub(now))
		}
	}
	o.tb = toolbarLayout{}
	if o.showToolbar() {
		o.tb = o.layoutToolbar()
	}

	root := ui.Box(c).Fill().Cursor(o.cursor()).HandleInput(o.input).Draw(o.paint).Bind(&o.focus)
	label := "截图画布"
	if o.sess.whiteboard {
		label = "白板画布"
	}
	if o.hint != "" && o.text == nil && (o.sess.blurBusy || time.Since(o.hintAt) <= 2500*time.Millisecond) {
		label += " · " + o.hint
	}
	root.Label(label)
	// The overlay takes the keyboard while it captures; the text being typed
	// takes it for itself, and commitText gives it back.
	root.Focusable().AutoFocus()
	if o.sess.whiteboard && o.sess.project != nil {
		if drop, ok := ui.DropData(root, imageDrop); ok {
			o.sess.dropBoardImages(drop.Data)
		}
	}

	if o.text != nil {
		o.buildText(c)
	}
	if form := o.sess.dimensions; form != nil {
		o.buildDimensions(c, form)
	}
	hasToolbar := o.hasSel && o.tb.panel.W > 0
	if hasToolbar {
		ui.Box(c.Key("toolbar")).
			Role(ui.RoleGroup).Label("截图工具栏").
			Absolute().Left(o.tb.panel.X).Top(o.tb.panel.Y).
			Size(o.tb.panel.W, o.tb.panel.H).
			Cursor(ui.CursorDefault).
			KeepFocus().
			// A board's bar stays on show during a drag, but lets the
			// pointer run the gesture under it.
			IgnoreInput(o.sess.mode != modeIdle && o.sess.mode != modeText).
			HandleInput(o.toolbarInput).
			Draw(o.paintToolbar)
	}
	o.buildTextGrips(c)
	if hasToolbar {
		overMounted := o.buildTextFont(c)
		overMounted = o.buildWatermarkInput(c) || overMounted
		if o.sess.numEdit != nil && o.sess.numEdit.owner == o {
			o.buildNumericEdit(c)
		}
		if o.text == nil && !overMounted {
			ui.Box(c.Key("toolbar-tooltip")).
				Absolute().Fill().
				IgnoreInput(true).
				Draw(func(p *ui.Painter, _ ui.Rect) {
					o.paintTooltip(p, o.area())
				})
		}
	} else {
		if o.wmInputFocused {
			o.blurWatermarkInput()
		}
		if o.sess.numEdit != nil && o.sess.numEdit.owner == o {
			o.sess.cancelNumericEdit(true)
		}
	}
	o.buildRedactionRemoval(c)
	if o.sess.whiteboard && o.sess.project != nil {
		o.buildBoardStyle(c)
	}
}

func (o *overlay) buildRedactionRemoval(c *ui.Context) {
	if o.mode != modeIdle || o.tool != toolSelect || o.sess.blurBusy || o.sess.replay != nil {
		return
	}
	index := o.annots.selected()
	if index < 0 || o.annots.list[index].tool != toolRedact {
		return
	}
	mark := o.annots.list[index]
	area := o.area().inset(4)
	bounds := o.toViewBox(boxBetween(mark.from, mark.to)).intersected(area)
	if bounds.empty() {
		return
	}
	button := box{X: bounds.center().X - 55, Y: bounds.Y - 34, W: 110, H: 28}
	if button.Y < area.Y || !button.intersected(o.tb.panel).empty() {
		button.Y = bounds.maxY() + 6
	}
	button = button.clamp(area)
	ui.Button(c.Key("remove-redaction"), "移除此处遮挡").
		Absolute().Left(button.X).Top(button.Y).Size(button.W, button.H).
		KeepFocus().OnClick(func() {
		o.annots.removeAt(index)
		o.sess.refresh(nil)
	})
}

func (o *overlay) cursor() ui.Cursor {
	if o.sess.project != nil {
		switch o.mode {
		case modeMoveSel, modeMoveAnnot, modeRotateAnnot, modeResizeAnnot, modePanBoard:
			return ui.CursorGrabbing
		case modeDraw, modePolyline:
			return ui.CursorCrosshair
		case modeText:
			return ui.CursorDefault
		}
		if o.tool != toolSelect {
			if o.tool == toolWatermark {
				return ui.CursorDefault
			}
			return ui.CursorCrosshair
		}
		pointer := o.toScreen(o.ptr)
		if !o.hasSel || !o.sel.contains(pointer) {
			return ui.CursorDefault
		}
		if o.ptrKnown {
			if index, grip := o.editGripAt(pointer); index >= 0 {
				return annotGripCursor(grip)
			}
			if index := o.annots.selected(); index >= 0 && dist(pointer, rotationGrip(o.annots.list[index])) <= 11 {
				return ui.CursorGrab
			}
			if o.annots.lastAt(pointer) >= 0 {
				return ui.CursorMove
			}
		}
		return ui.CursorDefault
	}
	switch o.mode {
	case modeDragSel:
		return ui.CursorCrosshair
	case modeMoveSel, modeMoveAnnot, modeRotateAnnot, modeResizeAnnot, modePanBoard:
		return ui.CursorGrabbing
	case modeResizeSel:
		return resizeCursor(o.handle)
	case modeDraw, modePolyline:
		return ui.CursorCrosshair
	case modeText:
		return ui.CursorDefault
	}
	if !o.hasSel {
		return ui.CursorCrosshair
	}
	pointer := o.toScreen(o.ptr)
	if !o.sel.contains(pointer) {
		return ui.CursorCrosshair
	}
	if o.tool == toolSelect && hasRedaction(o.annots.list) {
		return ui.CursorDefault
	}
	if index, _ := o.editGripAt(pointer); index >= 0 {
		return ui.CursorCrosshair
	}
	if grip := selectionHandle(o.sel, pointer); grip != handleNone && o.sess.project == nil && !o.sess.region.fixed() {
		return resizeCursor(grip)
	}
	switch o.tool {
	case toolSelect:
		return ui.CursorMove
	case toolWatermark:
		return ui.CursorDefault
	default:
		return ui.CursorCrosshair
	}
}

// annotGripCursor is the cursor of a corner of an annotation: its corners
// run clockwise from the top left.
func annotGripCursor(grip int) ui.Cursor {
	switch grip {
	case 0, 4:
		return ui.CursorResizeNWSE
	case 2, 6:
		return ui.CursorResizeNESW
	case 1, 5:
		return ui.CursorResizeNS
	case 3, 7:
		return ui.CursorResizeEW
	}
	return ui.CursorCrosshair
}

func resizeCursor(grip handle) ui.Cursor {
	switch grip {
	case handleN, handleS:
		return ui.CursorResizeNS
	case handleW, handleE:
		return ui.CursorResizeEW
	case handleNW, handleSE:
		return ui.CursorResizeNWSE
	case handleNE, handleSW:
		return ui.CursorResizeNESW
	default:
		return ui.CursorDefault
	}
}

// accent is the color the selection and its grips are drawn in.
var accent = ui.RGBA(10, 132, 255, 1)

// paint draws the frozen picture, the selection, the annotations, the
// crosshair, the magnifier and the hints.
func (o *overlay) paint(p *ui.Painter, _ ui.Rect) {
	if o.sess.project != nil {
		o.paintProject(p)
		return
	}
	if o.shot == nil || o.bmp == nil {
		return // the capture is over and its picture gone
	}
	area := o.area()
	origin := o.origin()
	// The display as it was, shifted by where the window sits on it.
	p.ImageRegion(o.bmp, ui.Rect{}, ui.Rect{
		X: -o.pos.X, Y: -o.pos.Y,
		W: float32(o.shot.Display.Bounds.Dx()),
		H: float32(o.shot.Display.Bounds.Dy()),
	}, ui.ImageOptions{})
	if replay := o.sess.replay; replay != nil {
		o.paintReplay(p, replay)
		return
	}

	if !o.hasSel && o.mode == modeIdle && o.hasHover {
		o.paintWindowHover(p, area)
	}

	sel := o.toViewBox(o.sel)
	if (o.hasSel || o.mode == modeDragSel) && !sel.empty() {
		o.paintSelection(p, area, sel, origin)
	}

	// The loupe is only needed while picking or fine-tuning the region.
	onToolbar := o.tb.panel.contains(o.ptr)
	busy := o.hasSel && o.mode != modeResizeSel
	if o.ptrKnown && !onToolbar && (o.mode == modeDragSel || !o.hasSel) {
		p.Fill(ui.Rect{X: 0, Y: o.ptr.Y, W: area.W, H: 1}, ui.RGBA(255, 255, 255, 0.55), 0)
		p.Fill(ui.Rect{X: o.ptr.X, Y: 0, W: 1, H: area.H}, ui.RGBA(255, 255, 255, 0.55), 0)
	}
	if o.ptrKnown && !onToolbar && (!busy || o.precise) && o.mode != modeDraw && o.mode != modeText {
		o.paintMagnifier(p, area)
	}
	if o.text == nil {
		o.paintHint(p, area)
	}
}

// paintSelection draws the frame of the selection, what is on it, and the
// grips that change it. sel is in the view's points.
func (o *overlay) paintSelection(p *ui.Painter, area, sel box, origin pt) {
	visible := sel.intersected(area)
	if visible.empty() {
		return
	}
	o.paintDim(p, area, visible)
	// Annotations belong to the selection: what leaves it stays out of the
	// export too.
	p.Clip(sel.rect(), 0, func() {
		o.paintEditorMarks(p, origin.X, origin.Y)
		if o.cur != nil {
			o.cur.paint(p, origin.X, origin.Y)
			if (o.cur.tool == toolMosaic || o.cur.tool == toolBlur) && len(o.cur.mosaic().points) == 0 {
				bounds := o.toViewBox(o.cur.mosaicArea()).rect()
				p.Stroke(bounds, ui.RGBA(0, 0, 0, 0.8), 0, 2)
				p.StrokeDashed(bounds, ui.RGBA(255, 255, 255, 1), 0, 1)
			}
		}
		if wm := o.effectiveWatermark(); wm != nil {
			paintWatermarkAnchored(p, visible, sel.center(), *wm)
		}
		if i := o.annots.selected(); i >= 0 && o.tool == toolSelect && o.mode != modeText {
			mark := o.annots.list[i]
			if mark.tool != toolText || !mark.text().boxed {
				p.Stroke(o.toViewBox(mark.bounds()).rect(), accent, 0, 1)
				o.paintEditGrips(p)
			}
		}
	})
	// The frame itself.
	p.Clip(area.rect(), 0, func() {
		p.Stroke(sel.rect(), accent, 0, 1)
		if o.sess.rounded {
			p.Stroke(sel.rect(), ui.RGBA(255, 255, 255, 0.9), 16, 1)
		}
	})
	if !o.sess.region.fixed() {
		o.paintHandles(p, sel, area)
	}
	if (o.hasSel || o.mode == modeDragSel) && o.sess.labelHost() == o {
		o.paintSizeLabel(p, sel)
	}
	if o.tool == toolSelect && o.mode == modeIdle && o.hasSel {
		o.paintRotationGrip(p)
	}
	// The lines a drag snapped to show over everything, outside the frame
	// as well as inside it.
	p.Clip(area.rect(), 0, func() {
		paintGuides(p, o.guides, origin.X, origin.Y)
	})
}

// paintWindowHover shows what a click would pick — the control the
// accessibility API found under the pointer, else the window — with the
// frame, the name and the size of that target alone.
func (o *overlay) paintWindowHover(p *ui.Painter, area box) {
	win := o.toViewBox(o.hover).intersected(area)
	if win.empty() {
		return
	}
	o.paintDim(p, area, win) // the window inside stays bright, for context
	pick := o.sess.hoverPick(o)
	if !pick.ok {
		return
	}
	target := o.toViewBox(pick.bounds).intersected(area)
	if target.empty() {
		return
	}
	label := ""
	if pick.control != nil {
		// The control is the target: it takes the frame of emphasis, and
		// the window falls back to a dashed outline around it.
		p.StrokeDashed(win.rect(), ui.RGBA(255, 255, 255, 0.55), 0, 1)
		label = pick.control.label
	} else {
		if o.hoverWin != nil {
			label = o.hoverWin.Owner
			if o.hoverWin.Title != "" {
				label += " — " + o.hoverWin.Title
			}
		}
		size := itoa(int(round(o.hover.W))) + " × " + itoa(int(round(o.hover.H))) + " pt"
		if s := o.shot.Display.Scale; s != 1 {
			size += " · " + itoa(int(round(o.hover.W*float32(s)))) + " × " + itoa(int(round(o.hover.H*float32(s)))) + " px"
		}
		if label == "" {
			label = size
		} else {
			label += "　" + size
		}
	}
	p.Stroke(target.rect(), accent, 0, 2)
	o.paintBubble(p, area, target, label, ui.RGBA(20, 20, 22, 0.9))
}

// paintBubble draws a label above b, or inside its top when there is no
// room above.
func (o *overlay) paintBubble(p *ui.Painter, area, b box, label string, bg ui.Color) {
	if label == "" {
		return
	}
	tw, th := p.MeasureText(0, ui.Span{Text: label, Size: 12, Weight: 500})
	bw, bh := tw+14, th+8
	x := min(max(b.X, 4), area.W-bw-4)
	y := b.Y - bh - 6
	if y < 4 {
		y = b.Y + 6
	}
	p.Fill(ui.Rect{X: x, Y: y, W: bw, H: bh}, bg, 5)
	p.Text(x+7, y+4, label, 12, ui.RGBA(255, 255, 255, 0.95))
}

// paintDim covers all but the selection's part of the screen with a veil.
func (o *overlay) paintDim(p *ui.Painter, area, sel box) {
	veil := ui.RGBA(0, 0, 0, 0.45)
	sel = sel.clamp(area)
	if sel.Y > 0 {
		p.Fill(ui.Rect{X: 0, Y: 0, W: area.W, H: sel.Y}, veil, 0)
	}
	if sel.maxY() < area.H {
		p.Fill(ui.Rect{X: 0, Y: sel.maxY(), W: area.W, H: area.H - sel.maxY()}, veil, 0)
	}
	if sel.X > 0 {
		p.Fill(ui.Rect{X: 0, Y: sel.Y, W: sel.X, H: sel.H}, veil, 0)
	}
	if sel.maxX() < area.W {
		p.Fill(ui.Rect{X: sel.maxX(), Y: sel.Y, W: area.W - sel.maxX(), H: sel.H}, veil, 0)
	}
}

// paintHandles draws the grips of the selection's frame: four corners and
// the middle of each side, where this window shows them.
func (o *overlay) paintHandles(p *ui.Painter, sel, area box) {
	if sel.W < 12 || sel.H < 12 {
		return
	}
	c := sel.center()
	points := []pt{
		{X: sel.X, Y: sel.Y},
		{X: sel.maxX(), Y: sel.Y},
		{X: sel.X, Y: sel.maxY()},
		{X: sel.maxX(), Y: sel.maxY()},
		{X: c.X, Y: sel.Y},
		{X: c.X, Y: sel.maxY()},
		{X: sel.X, Y: c.Y},
		{X: sel.maxX(), Y: c.Y},
	}
	for _, q := range points {
		if !area.inset(-4).contains(q) {
			continue
		}
		r := ui.Rect{X: q.X - 3.5, Y: q.Y - 3.5, W: 7, H: 7}
		p.Fill(r, ui.RGBA(255, 255, 255, 1), 1.5)
		p.Stroke(r, accent, 1.5, 1)
	}
}

// paintSizeLabel shows the selection's size by its top-left corner.
func (o *overlay) paintSizeLabel(p *ui.Painter, sel box) {
	pw, ph := o.sess.pixelSize()
	label := formatPoints(o.sel.W) + " × " + formatPoints(o.sel.H) + " pt · " + itoa(pw) + " × " + itoa(ph) + " px"
	o.paintBubble(p, o.area(), sel, label, ui.RGBA(20, 20, 22, 0.9))
}

func formatPoints(size float32) string {
	return strings.TrimRight(strings.TrimRight(strconv.FormatFloat(float64(size), 'f', 2, 32), "0"), ".")
}

// zoom is the magnification of the loupe.
const zoom = 8

// paintMagnifier draws the pixel loupe at the pointer: the pixels of the
// picture around it, their color and where they are.
func (o *overlay) paintMagnifier(p *ui.Painter, area box) {
	if o.bmp == nil {
		return
	}
	const side = 148
	const header = 24
	// Where it goes: below and right of the pointer, flipped near an edge.
	x := o.ptr.X + 20
	y := o.ptr.Y + 20
	if x+side+4 > area.W {
		x = o.ptr.X - side - 20
	}
	if y+side+header+4 > area.H {
		y = o.ptr.Y - side - header - 20
	}
	x = min(max(x, 4), area.W-side-4)
	y = min(max(y, 4), area.H-side-header-4)

	// The pixels around the pointer, at the display's resolution.
	pixel := o.cursorPixel()
	cx, cy := float32(pixel.X)+0.5, float32(pixel.Y)+0.5
	half := float32(side-2) / (2 * zoom)
	src := ui.Rect{X: cx - half, Y: cy - half, W: 2 * half, H: 2 * half}

	p.Fill(ui.Rect{X: x, Y: y, W: side, H: side + header}, ui.RGBA(24, 24, 26, 0.96), 6)
	p.Clip(ui.Rect{X: x + 1, Y: y + 1, W: side - 2, H: side - 2}, 5, func() {
		p.ImageRegion(o.loupeImage(), src, ui.Rect{X: x + 1, Y: y + 1, W: side - 2, H: side - 2}, ui.ImageOptions{})
	})
	// The pixel under the pointer, ringed.
	center := ui.Rect{X: x + side/2 - zoom/2, Y: y + side/2 - zoom/2, W: zoom, H: zoom}
	p.Stroke(center, ui.RGBA(255, 255, 255, 0.9), 0, 1)
	p.Stroke(ui.Rect{X: center.X - 1, Y: center.Y - 1, W: center.W + 2, H: center.H + 2}, ui.RGBA(0, 0, 0, 0.5), 0, 1)

	// Its color, its hex code and its place on the screen.
	value := o.shot.Image.RGBAAt(pixel.X, pixel.Y)
	r8, g8, b8 := value.R, value.G, value.B
	hex := "#" + hex2(r8) + hex2(g8) + hex2(b8)
	swatch := ui.Rect{X: x + 6, Y: y + side + 5, W: 13, H: 13}
	p.Fill(swatch, ui.RGBA(r8, g8, b8, 1), 3)
	p.Stroke(swatch, ui.RGBA(255, 255, 255, 0.35), 3, 1)
	p.Text(x+26, y+side+5, hex, 12, ui.RGBA(255, 255, 255, 0.95))
	pos := itoa(pixel.X) + "," + itoa(pixel.Y)
	tw, _ := p.MeasureText(0, ui.Span{Text: pos, Size: 11})
	p.Text(x+side-tw-6, y+side+6, pos, 11, ui.RGBA(255, 255, 255, 0.65))
	p.Stroke(ui.Rect{X: x, Y: y, W: side, H: side + header}, ui.RGBA(255, 255, 255, 0.16), 6, 1)
}

// hintActive reports whether the moment's hint is still on show.
func (o *overlay) hintActive() bool {
	return o.hint != "" && (o.sess.blurBusy || time.Since(o.hintAt) <= 2500*time.Millisecond)
}

// paintHint draws the line of keys at the bottom of the window.
func (o *overlay) paintHint(p *ui.Painter, area box) {
	text := o.hint
	if text == "" || (!o.sess.blurBusy && time.Since(o.hintAt) > 2500*time.Millisecond) {
		text = ""
	}
	if text == "" {
		if !o.hasSel {
			keys := o.sess.app.keys()
			switch {
			case o.sess.pickColor:
				text = "单击取色　·　" + keys.keyHint("confirm") + " 确认　·　" + keys.keyHint("cancel") + " 取消"
			case o.sess.windowOnly:
				text = "单击选择窗口　·　" + keys.keyHint("region") + " 返回区域"
			default:
				text = "拖选区域　·　" + keys.keyHint("dimensions") + " 尺寸　·　" + keys.keyHint("window") + " 窗口 / " + keys.keyHint("display") + " 全屏"
			}
		} else {
			return
		}
	}
	o.paintPill(p, area, text)
}

// paintPill draws a line of text in a pill at the bottom of the view.
func (o *overlay) paintPill(p *ui.Painter, area box, text string) {
	tw, th := p.MeasureText(0, ui.Span{Text: text, Size: 12.5, Weight: 500})
	bw, bh := tw+24, th+14
	x := (area.W - bw) / 2
	y := area.H - bh - 24
	// The toolbar has the bottom of the window when the selection reaches
	// there, and the hint steps aside: a button explains itself already.
	if o.tb.panel.W > 0 && (box{X: x, Y: y, W: bw, H: bh}).covers(o.tb.panel) {
		return
	}
	p.Fill(ui.Rect{X: x, Y: y, W: bw, H: bh}, ui.RGBA(20, 20, 22, 0.85), bh/2)
	p.Stroke(ui.Rect{X: x, Y: y, W: bw, H: bh}, ui.RGBA(255, 255, 255, 0.12), bh/2, 1)
	p.Text(x+12, y+7, text, 12.5, ui.RGBA(255, 255, 255, 0.92))
}

// paintTooltip draws the name of the toolbar button under the pointer.
func (o *overlay) paintTooltip(p *ui.Painter, area box) {
	if o.tb.hover < 0 || o.tb.hover >= len(o.tb.items) {
		return
	}
	it := o.tb.items[o.tb.hover]
	if o.sess.numEdit != nil && o.sess.numEdit.owner == o && it.numeric != numNone && it.numeric == o.sess.numEdit.target.kind {
		return
	}
	text := it.tooltip(o.sess.app.keys())
	if text == "" {
		return
	}
	tw, th := p.MeasureText(0, ui.Span{Text: text, Size: 12})
	bw, bh := tw+16, th+9
	x := min(max(it.b.center().X-bw/2, 6), area.W-bw-6)
	y := it.b.Y - bh - 8
	if y < 4 {
		y = it.b.maxY() + 8
	}
	if y+bh > area.H-4 {
		return
	}
	p.Fill(ui.Rect{X: x, Y: y, W: bw, H: bh}, ui.RGBA(24, 24, 28, 0.96), 7)
	p.Stroke(ui.Rect{X: x, Y: y, W: bw, H: bh}, ui.RGBA(255, 255, 255, 0.14), 7, 1)
	p.Text(x+8, y+4.5, text, 12, ui.RGBA(255, 255, 255, 0.92))
}
