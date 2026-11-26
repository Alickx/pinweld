package main

import (
	"image"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"snipaste/internal/ax"
	"snipaste/internal/screen"
)

// mode is what the pointer does in a capture.
type mode int

const (
	// modeIdle waits for the user to pick a region: the pointer draws a
	// crosshair and the magnifier follows it.
	modeIdle mode = iota
	// modeDragSel drags out the selection.
	modeDragSel
	// modeMoveSel moves it.
	modeMoveSel
	// modeResizeSel drags one of its handles.
	modeResizeSel
	// modeDraw draws an annotation from the point pressed to the one
	// released.
	modeDraw
	// modeText edits a text annotation at the pointer.
	modeText
	// modeMoveAnnot moves an annotation the pointer took.
	modeMoveAnnot
	// modeRotateAnnot turns one around its center.
	modeRotateAnnot
)

// handle is a grip of the selection's frame.
type handle int

const (
	handleNone handle = iota
	handleN
	handleS
	handleW
	handleE
	handleNW
	handleNE
	handleSW
	handleSE
)

// editor is what a capture edits, shared by the overlay of every display:
// the selection in screen points, so that one drag can cross displays, the
// annotations on it, the tool in effect, and the guides a drag snapped to.
type editor struct {
	sess *session

	// sel is the selection in screen points, and hasSel says there is one.
	sel    box
	hasSel bool
	mode   mode
	// handle is the grip being dragged, when mode is modeResizeSel.
	handle handle
	drag   struct {
		// start is where the press began, in screen points; sel the
		// selection as it was, and annot the annotation as it was.
		start pt
		sel   box
		annot annot
		// angle is the direction the pointer began at, for a turn.
		angle float32
	}

	tool     tool
	color    ui.Color
	width    float32
	fontSize float32
	block    int
	// corner is the radius a new rectangle is drawn with.
	corner float32
	// snap aligns annotations and the selection with what is around them.
	snap bool

	annots annots
	// cur is the annotation being drawn, and moving the one being dragged.
	cur    *annot
	moving int
	// guides are the lines the drag in progress snapped to.
	guides []guide

	// hint is a line shown at the bottom of the window for a moment.
	hint     string
	hintAt   time.Time
	lastCopy string
}

// overlay is one window over one display, showing that display frozen, with
// the selection and the annotations on it.
type overlay struct {
	*editor
	win *mygo.Window
	// shot is what the display showed as the capture began, and bmp its
	// bitmap, which the window draws and the export crops.
	shot *screen.Shot
	bmp  *ui.Bitmap
	// pos is where the window sits, in points from the display's corner: it
	// is 0,0 unless the system moved the window out of the menu bar's way.
	pos pt
	// size is the window's, in points, and frame the work area it covers.
	size  image.Point
	frame image.Rectangle
	// ready tells that pos and size were measured from the window.
	ready bool

	// ptr is the pointer in the view's points, and mods the modifiers held
	// with it: Shift draws a square, Alt from the center.
	ptr      pt
	ptrKnown bool
	mods     ui.Modifiers

	// hover is the window under the pointer, in screen points, which a
	// click picks instead of dragging a region; hoverCtrl is the control
	// in it that the accessibility API found there.
	hover     box
	hoverWin  *screen.Window
	hoverCtrl box
	ctrlLabel string
	hasHover  bool

	// text is the text being typed, if any, in this window.
	text *textEdit

	// focus is the keyboard of the overlay's view, which the text being
	// typed takes for itself and gives back.
	focus ui.Handle

	tb toolbarLayout
}

// textEdit is a text annotation being typed.
type textEdit struct {
	// pos is where it is typed, in the view's points.
	pos   pt
	value string
	// editing is the text annotation being changed, -1 for a new one.
	editing int
}

// newOverlay makes the overlay of a display, showing its frozen picture. The
// window comes with open, once every overlay of the capture is known: the
// first view of one asks the others where they are.
func newOverlay(s *session, shot screen.Shot, frame image.Rectangle) *overlay {
	return &overlay{
		editor: s.editor,
		shot:   &shot,
		bmp:    ui.NewBitmap(shot.Image).Pixelated(),
		frame:  frame,
	}
}

// open makes the window of an overlay and shows it.
func (o *overlay) open() {
	if o.win != nil || o.shot == nil {
		return
	}
	frame := o.frame
	o.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "截图",
		Frameless: true,
		// A panel floats over every app and space, and takes the keyboard
		// without activating the app, which is what a capture overlay is.
		Panel:             true,
		AlwaysOnTop:       true,
		Hidden:            true,
		Width:             frame.Dx(),
		Height:            frame.Dy(),
		Content:           ui.View(o.view),
		DisableFullScreen: true,
		DisableResize:     true,
		DisableMove:       true,
	})
	// A window of 0,0 would center itself, so the overlay places itself: over
	// the work area of the display, which the menu bar and the Dock leave.
	o.win.SetBounds(mygo.Rectangle{X: frame.Min.X, Y: frame.Min.Y, Width: frame.Dx(), Height: frame.Dy()})
	o.win.Show()
	o.win.Focus()
}

// measure reads where the window ended up, which the system decides: it can
// keep a window out of the menu bar, for one that cannot cover it.
func (o *overlay) measure() {
	defer func() { o.ready = true }()
	if o.win == nil || o.shot == nil {
		return
	}
	b := o.win.Bounds()
	origin := o.shot.Display.Bounds.Min
	o.pos = pt{X: float32(b.X - origin.X), Y: float32(b.Y - origin.Y)}
	o.size = image.Pt(max(b.Width, 1), max(b.Height, 1))
	// The pointer may already be over the display: start the magnifier
	// there rather than at the corner.
	cp := mygo.Screen.CursorScreenPoint()
	o.ptr = pt{X: float32(cp.X - b.X), Y: float32(cp.Y - b.Y)}
	o.ptrKnown = o.area().contains(o.ptr)
	o.trackWindow()
	// A selection with one of everything, to look at while the app is built:
	// SNIPASTE_DEMO=1 SNIPASTE_CAPTURE_ON_START=1 go run .
	if os.Getenv("SNIPASTE_DEMO") != "" {
		o.demo()
	}
}

// demo fills the overlay with a selection and one annotation of each kind,
// for looking at the drawing without a pointer: a development aid.
func (o *overlay) demo() {
	area := o.area()
	w := min(area.W*0.6, 620)
	h := min(area.H*0.55, 380)
	local := box{X: (area.W - w) / 2, Y: (area.H - h) / 2, W: w, H: h}
	o.sel = o.toScreenBox(local)
	o.hasSel = true
	o.tool = toolRect
	o.ptr = pt{X: local.X + local.W*0.72, Y: local.Y + local.H + 40}
	o.ptrKnown = true
	o.corner = 12
	s := o.sel
	mk := func(t tool, ax, ay, bx, by float32, f func(*annot)) {
		a := annot{tool: t, color: palette[1], width: 3, fontSize: 22, from: pt{X: s.X + s.W*ax, Y: s.Y + s.H*ay}, to: pt{X: s.X + s.W*bx, Y: s.Y + s.H*by}}
		if f != nil {
			f(&a)
		}
		o.annots.list = append(o.annots.list, a)
	}
	mk(toolRect, 0.05, 0.08, 0.32, 0.36, func(a *annot) { a.radius = 14 })
	mk(toolEllipse, 0.38, 0.06, 0.62, 0.34, func(a *annot) { a.color = palette[3] })
	mk(toolArrow, 0.66, 0.1, 0.92, 0.34, func(a *annot) { a.color = palette[0] })
	mk(toolText, 0.05, 0.45, 0, 0, func(a *annot) { a.text, a.color = "示例文字 Example", palette[4] })
	mk(toolNumber, 0.4, 0.42, 0, 0, func(a *annot) { a.num = 1 })
	mk(toolPen, 0.05, 0.75, 0, 0, func(a *annot) {
		for i := 0; i < 12; i++ {
			a.pts = append(a.pts, pt{X: a.from.X + float32(i)*18, Y: a.from.Y - float32(i%3)*12})
		}
	})
	mk(toolMarker, 0.5, 0.8, 0, 0, func(a *annot) {
		a.color = palette[2]
		for i := 0; i < 10; i++ {
			a.pts = append(a.pts, pt{X: a.from.X + float32(i)*16, Y: a.from.Y})
		}
	})
	mk(toolMosaic, 0.72, 0.42, 0.95, 0.75, func(a *annot) {
		a.mosaic = o.bakeMosaic(a)
	})
}

// area is the view's box in its own points.
func (o *overlay) area() box { return box{W: float32(o.size.X), H: float32(o.size.Y)} }

// origin is the screen point of the view's top-left corner.
func (o *overlay) origin() pt {
	if o.shot == nil {
		return pt{}
	}
	return pt{
		X: float32(o.shot.Display.Bounds.Min.X) + o.pos.X,
		Y: float32(o.shot.Display.Bounds.Min.Y) + o.pos.Y,
	}
}

// viewArea returns what the window shows, in screen points.
func (o *overlay) viewArea() box {
	origin := o.origin()
	return box{X: origin.X, Y: origin.Y, W: float32(o.size.X), H: float32(o.size.Y)}
}

// toScreen converts a point of the view to screen points.
func (o *overlay) toScreen(p pt) pt {
	origin := o.origin()
	return pt{X: p.X + origin.X, Y: p.Y + origin.Y}
}

// toView converts a point of the screen to the view's points.
func (o *overlay) toView(p pt) pt {
	origin := o.origin()
	return pt{X: p.X - origin.X, Y: p.Y - origin.Y}
}

// toScreenBox converts a box of the view to screen points.
func (o *overlay) toScreenBox(b box) box {
	origin := o.origin()
	return b.shifted(origin.X, origin.Y)
}

// toViewBox converts a box of the screen to the view's points.
func (o *overlay) toViewBox(b box) box {
	origin := o.origin()
	return b.shifted(-origin.X, -origin.Y)
}

// view builds the window of an overlay: the frozen picture with everything
// on it, the toolbar over that, and the text being typed.
func (o *overlay) view(c *ui.Context) {
	if !o.ready {
		o.measure()
	}
	o.tb = toolbarLayout{}
	if o.hasSel && o.sess.toolbarHost() == o {
		o.tb = o.layoutToolbar()
	}

	if o.win != nil {
		o.win.SetTitle("截图")
	}
	root := ui.Box(c).Fill().Cursor(ui.CursorNone).HandleInput(o.input).Draw(o.paint).Bind(&o.focus)
	// The overlay takes the keyboard while it captures; the text being typed
	// takes it for itself, and commitText gives it back.
	root.Focusable().AutoFocus()

	if o.text != nil {
		o.buildText(c)
	}
	if o.hasSel && o.tb.panel.W > 0 {
		ui.Box(c).Key("toolbar").
			Absolute().Left(o.tb.panel.X).Top(o.tb.panel.Y).
			Size(o.tb.panel.W, o.tb.panel.H).
			Background(ui.RGBA(28, 28, 32, 0.96)).Radius(14).
			Border(1, ui.RGBA(255, 255, 255, 0.10)).
			Shadow(0, 10, 26, 2, ui.RGBA(0, 0, 0, 0.5)).
			Cursor(ui.CursorDefault).
			HandleInput(o.toolbarInput).
			Draw(o.paintToolbar)
	}
}

// buildText builds the editor of a text annotation where it is typed.
func (o *overlay) buildText(c *ui.Context) {
	fontSize := o.fontSize
	lines := 1 + countLines(o.text.value)
	w := float32(260)
	h := float32(lines)*fontSize*1.4 + 16
	b := box{X: o.text.pos.X, Y: o.text.pos.Y, W: w, H: h}.clamp(o.area().inset(4))
	input := ui.TextArea(c.Key("text"), &o.text.value).
		Absolute().Left(b.X).Top(b.Y).Size(b.W, b.H).
		FontSize(fontSize).
		TextColor(o.color).
		Background(ui.RGBA(0, 0, 0, 0.28)).Radius(4).Padding(4)
	input.Focus()
	if input.Submitted() {
		// A text area submits on Enter only with a modifier; keep it simple
		// and let the pointer or Escape finish the text.
	}
}

// countLines returns the number of line breaks in s.
func countLines(s string) int {
	n := 0
	for _, r := range s {
		if r == '\n' {
			n++
		}
	}
	return n
}

// accent is the color the selection and its grips are drawn in.
var accent = ui.RGBA(10, 132, 255, 1)

// paint draws the frozen picture, the selection, the annotations, the
// crosshair, the magnifier and the hints.
func (o *overlay) paint(p *ui.Painter, r ui.Rect) {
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

	if !o.hasSel && o.mode == modeIdle && o.hasHover {
		o.paintWindowHover(p, area)
	}

	sel := o.toViewBox(o.sel)
	if (o.hasSel || o.mode == modeDragSel) && !sel.empty() {
		o.paintSelection(p, area, sel, origin)
	}

	// The crosshair follows the pointer while a region is being picked, and
	// the loupe with it, unless it is busy on what it already picked: inside
	// the selection or on the toolbar.
	onToolbar := o.tb.panel.contains(o.ptr)
	busy := o.hasSel && o.mode == modeIdle && (sel.contains(o.ptr) || onToolbar)
	if o.ptrKnown && !onToolbar && (o.mode == modeDragSel || !o.hasSel) {
		p.Fill(ui.Rect{X: 0, Y: o.ptr.Y, W: area.W, H: 1}, ui.RGBA(255, 255, 255, 0.55), 0)
		p.Fill(ui.Rect{X: o.ptr.X, Y: 0, W: 1, H: area.H}, ui.RGBA(255, 255, 255, 0.55), 0)
	}
	if o.ptrKnown && !busy && o.mode != modeDraw && o.mode != modeText {
		o.paintMagnifier(p, area)
	}
	if o.text == nil {
		o.paintTooltip(p, area)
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
		paintAnnots(p, o.annots.list, origin.X, origin.Y)
		if o.cur != nil {
			o.cur.paint(p, origin.X, origin.Y)
		}
	})
	// The frame itself.
	p.Clip(area.rect(), 0, func() {
		p.Stroke(sel.rect(), accent, 0, 1)
	})
	o.paintHandles(p, sel, area)
	if (o.hasSel || o.mode == modeDragSel) && o.sess.labelHost() == o {
		o.paintSizeLabel(p, sel)
	}
	if o.tool == toolSelect && o.mode == modeIdle && o.hasSel {
		o.paintRotationGrip(p, origin)
	}
	// The lines a drag snapped to show over everything, outside the frame
	// as well as inside it.
	p.Clip(area.rect(), 0, func() {
		paintGuides(p, o.guides, origin.X, origin.Y)
	})
}

// paintWindowHover shows the window a click would pick: its frame, what it
// is, and how big it is. A control of it that the accessibility API found
// under the pointer shows inside.
func (o *overlay) paintWindowHover(p *ui.Painter, area box) {
	b := o.toViewBox(o.hover).intersected(area)
	if b.empty() {
		return
	}
	o.paintDim(p, area, b)
	p.Stroke(b.rect(), accent, 0, 2)
	label := ""
	kind := ""
	if o.hoverWin != nil {
		label = o.hoverWin.Owner
		if o.hoverWin.Title != "" {
			label += " — " + o.hoverWin.Title
		}
	}
	if !o.hoverCtrl.empty() {
		c := o.toViewBox(o.hoverCtrl).intersected(area)
		if !c.empty() {
			p.Stroke(c.rect(), ui.RGBA(255, 255, 255, 0.92), 2, 1.5)
			kind = o.ctrlLabel
		}
	}
	size := itoa(int(round(o.hover.W))) + " × " + itoa(int(round(o.hover.H)))
	if s := o.shot.Display.Scale; s != 1 {
		size += " · " + itoa(int(round(o.hover.W*float32(s)))) + " × " + itoa(int(round(o.hover.H*float32(s)))) + " px"
	}
	// The label names the control when there is one, and sits with it
	// rather than with the window it is part of.
	anchor := b
	if kind != "" {
		label = kind
		anchor = o.toViewBox(o.hoverCtrl).intersected(area)
	} else if label == "" {
		label = size
	} else {
		label += "　" + size
	}
	o.paintBubble(p, area, anchor, label, ui.RGBA(20, 20, 22, 0.9))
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
	w, h := o.selSize()
	label := itoa(w) + " × " + itoa(h)
	if pw, ph := o.sess.pixelSize(); pw != w || ph != h {
		label += " · " + itoa(pw) + " × " + itoa(ph) + " px"
	}
	o.paintBubble(p, o.area(), sel, label, ui.RGBA(20, 20, 22, 0.9))
}

// selSize returns the selection's size in points.
func (o *overlay) selSize() (w, h int) {
	return int(round(o.sel.W)), int(round(o.sel.H))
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
	scale := o.shot.Display.Scale
	cx := (o.ptr.X + o.pos.X) * float32(scale)
	cy := (o.ptr.Y + o.pos.Y) * float32(scale)
	half := float32(side) / (2 * zoom) * float32(scale)
	src := ui.Rect{X: cx - half, Y: cy - half, W: 2 * half, H: 2 * half}

	p.Fill(ui.Rect{X: x, Y: y, W: side, H: side + header}, ui.RGBA(24, 24, 26, 0.96), 6)
	p.Clip(ui.Rect{X: x + 1, Y: y + 1, W: side - 2, H: side - 2}, 5, func() {
		p.ImageRegion(o.bmp, src, ui.Rect{X: x + 1, Y: y + 1, W: side - 2, H: side - 2}, ui.ImageOptions{})
	})
	// The pixel under the pointer, ringed.
	center := ui.Rect{X: x + side/2 - zoom/2, Y: y + side/2 - zoom/2, W: zoom, H: zoom}
	p.Stroke(center, ui.RGBA(255, 255, 255, 0.9), 0, 1)
	p.Stroke(ui.Rect{X: center.X - 1, Y: center.Y - 1, W: center.W + 2, H: center.H + 2}, ui.RGBA(0, 0, 0, 0.5), 0, 1)

	// Its color, its hex code and its place on the screen.
	px := int(round((o.ptr.X + o.pos.X)))
	py := int(round((o.ptr.Y + o.pos.Y)))
	r8, g8, b8, _ := o.shot.At(image.Pt(px, py))
	hex := "#" + hex2(r8) + hex2(g8) + hex2(b8)
	swatch := ui.Rect{X: x + 6, Y: y + side + 5, W: 13, H: 13}
	p.Fill(swatch, ui.RGBA(r8, g8, b8, 1), 3)
	p.Stroke(swatch, ui.RGBA(255, 255, 255, 0.35), 3, 1)
	p.Text(x+26, y+side+5, hex, 12, ui.RGBA(255, 255, 255, 0.95))
	pos := itoa(px) + "," + itoa(py)
	tw, _ := p.MeasureText(0, ui.Span{Text: pos, Size: 11})
	p.Text(x+side-tw-6, y+side+6, pos, 11, ui.RGBA(255, 255, 255, 0.65))
	p.Stroke(ui.Rect{X: x, Y: y, W: side, H: side + header}, ui.RGBA(255, 255, 255, 0.16), 6, 1)
}

// paintHint draws the line of keys at the bottom of the window.
func (o *overlay) paintHint(p *ui.Painter, area box) {
	text := o.hint
	if text == "" || time.Since(o.hintAt) > 2500*time.Millisecond {
		text = ""
	}
	if text == "" {
		if !o.hasSel {
			text = "拖动选择区域　·　单击选中窗口　·　Esc 退出"
		} else {
			text = "Enter 复制　⌘S 保存　⌘T 贴图　⌘R 识别　⌘Z 撤销　⌥ 拖动旋转　Esc 取消"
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
	text := it.tooltip()
	if text == "" {
		return
	}
	tw, th := p.MeasureText(0, ui.Span{Text: text, Size: 12, Weight: 500})
	bw, bh := tw+16, th+9
	b := o.tb.items[o.tb.hover].b
	x := min(max(b.center().X-bw/2, 6), area.W-bw-6)
	y := o.tb.panel.Y - bh - 8
	if y < 4 {
		y = o.tb.panel.maxY() + 8
	}
	p.Fill(ui.Rect{X: x, Y: y, W: bw, H: bh}, ui.RGBA(24, 24, 28, 0.96), 7)
	p.Stroke(ui.Rect{X: x, Y: y, W: bw, H: bh}, ui.RGBA(255, 255, 255, 0.14), 7, 1)
	p.Text(x+8, y+4.5, text, 12, ui.RGBA(255, 255, 255, 0.92))
}

// flash shows a line at the bottom of the window for a moment.
func (e *editor) flash(msg string) {
	e.hint = msg
	e.hintAt = time.Now()
}

// input handles the pointer and the keys of the capture.
func (o *overlay) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerMove:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		if o.tb.hover >= 0 && !o.tb.panel.contains(o.ptr) {
			o.tb.hover = -1 // the pointer left the toolbar
		}
		o.trackWindow()
		o.dragging()
		return true
	case ui.InputPointerDown:
		o.sess.activate(o)
		o.sess.pointing(o)
		o.ptr, o.ptrKnown, o.mods = pt{X: ev.X, Y: ev.Y}, true, ev.Mods
		o.press(ev)
		return true
	case ui.InputPointerUp:
		o.ptr = pt{X: ev.X, Y: ev.Y}
		o.mods = ev.Mods
		o.release(ev)
		return true
	case ui.InputKeyDown:
		return o.key(ev)
	case ui.InputScroll, ui.InputZoom:
		return true
	}
	return false
}

// dragging follows the pointer while something is being dragged. Every
// overlay can take the move, which is how a drag that leaves the window it
// began in keeps going on the next: the selection is in screen points.
func (o *overlay) dragging() {
	sp := o.toScreen(o.ptr)
	switch o.mode {
	case modeDragSel:
		// The corner under the pointer is what a new region snaps: the
		// corner it came from stays where the drag began.
		end := sp
		if o.snap {
			end, o.guides = snapPoint(sp, o.dragTargets(), snapReach)
		} else {
			o.guides = nil
		}
		o.sel = draggedRegion(o.drag.start, end, o.mods).clamp(o.sess.area())
		o.sess.refresh(o)
	case modeMoveSel:
		next := o.drag.sel.shifted(sp.X-o.drag.start.X, sp.Y-o.drag.start.Y)
		next, o.guides = snappedBox(next, o.dragTargets(), o.snap)
		o.sel = next.clamp(o.sess.area())
		o.sess.refresh(o)
	case modeResizeSel:
		// A grip snaps the edges it drags, so the pointer is what snaps.
		p := sp
		if o.snap {
			p, o.guides = snapPoint(p, o.dragTargets(), snapReach)
		} else {
			o.guides = nil
		}
		next := resizeSelection(o.drag.sel, o.handle, p)
		if o.mods&ui.Shift != 0 {
			next = keepAspect(o.drag.sel, next, o.handle)
		}
		o.sel = next.clamp(o.sess.area())
		o.sess.refresh(o)
	case modeMoveAnnot:
		if o.moving < 0 || o.moving >= len(o.annots.list) {
			return
		}
		// From the annotation as the press found it, so that the moves
		// that come in order do not add up.
		next := o.drag.annot.moved(sp.X-o.drag.start.X, sp.Y-o.drag.start.Y)
		next, o.guides = snappedAnnot(next, o.annotTargets(o.moving), o.snap)
		o.annots.list[o.moving] = next
	case modeRotateAnnot:
		if o.moving < 0 || o.moving >= len(o.annots.list) {
			return
		}
		base := o.drag.annot
		rot := base.rot + angleTo(base.center(), sp) - o.drag.angle
		if o.mods&ui.Shift != 0 {
			// Shift turns in steps of fifteen degrees.
			rot = float32(round(rot/15)) * 15
		}
		o.annots.list[o.moving].rot = normalizeAngle(rot)
	case modeDraw:
		if o.cur == nil {
			return
		}
		switch o.cur.tool {
		case toolPen, toolMarker:
			last := o.cur.pts[len(o.cur.pts)-1]
			if dist(last, sp) >= 1.2 {
				o.cur.pts = append(o.cur.pts, sp)
			}
		case toolNumber, toolText:
			// A click, not a drag.
		default:
			to := sp
			if o.snap {
				to, o.guides = snapPoint(to, o.annotTargets(-1), snapReach)
			}
			o.cur.to = to
		}
	}
}

// dragTargets are what the selection lines up with while it moves: the
// displays it can cover, and the annotations on it.
func (o *overlay) dragTargets() []box {
	out := make([]box, 0, len(o.sess.overlays)+len(o.annots.list))
	for _, ov := range o.sess.overlays {
		if ov.shot != nil {
			out = append(out, ov.viewArea())
		}
	}
	for _, a := range o.annots.list {
		out = append(out, a.bounds())
	}
	return out
}

// annotTargets are what an annotation lines up with: the selection, and the
// other annotations. except is the one being dragged, -1 for none.
func (o *overlay) annotTargets(except int) []box {
	out := make([]box, 0, len(o.annots.list)+1)
	out = append(out, o.sel)
	for i, a := range o.annots.list {
		if i == except {
			continue
		}
		out = append(out, a.bounds())
	}
	return out
}

// snappedBox snaps b when snapping is on.
func snappedBox(b box, targets []box, on bool) (box, []guide) {
	if !on {
		return b, nil
	}
	return snapBox(b, targets, snapReach)
}

// snappedAnnot snaps an annotation through its box when snapping is on.
func snappedAnnot(a annot, targets []box, on bool) (annot, []guide) {
	if !on || a.rot != 0 {
		return a, nil
	}
	b := a.localBounds()
	next, guides := snapBox(b, targets, snapReach)
	dx, dy := next.X-b.X, next.Y-b.Y
	if dx == 0 && dy == 0 {
		return a, nil
	}
	return a.moved(dx, dy), guides
}

// trackWindow finds the window under the pointer, which a click picks: the
// smallest one, as the window in front of a region, in screen points.
func (o *overlay) trackWindow() {
	o.hasHover, o.hoverWin, o.hoverCtrl, o.ctrlLabel = false, nil, box{}, ""
	if o.hasSel || o.mode != modeIdle || o.sess == nil || !o.ptrKnown {
		return
	}
	sp := o.toScreen(o.ptr)
	at := image.Pt(int(round(sp.X)), int(round(sp.Y)))
	// The app in front first: a window of it is what a click means, before
	// one of another app that happens to lie there, as a see-through overlay
	// of a utility does. Then the smallest window: the one inside the other.
	own := os.Getpid()
	front := screen.FrontmostPID()
	if front == own {
		// An app that is not a bundle sees itself as the one in front.
		front = 0
	}
	pick := func(only int) (screen.Window, box, bool) {
		var best screen.Window
		var bestBox box
		found := false
		for _, w := range o.sess.wins {
			if w.PID == own || w.Layer != 0 || w.Alpha < 0.5 {
				continue
			}
			if only != 0 && w.PID != only {
				continue
			}
			if !image.Pt(at.X, at.Y).In(w.Bounds) {
				continue
			}
			b := box{
				X: float32(w.Bounds.Min.X),
				Y: float32(w.Bounds.Min.Y),
				W: float32(w.Bounds.Dx()),
				H: float32(w.Bounds.Dy()),
			}
			if b.intersected(o.viewArea()).W < 24 || b.intersected(o.viewArea()).H < 24 {
				continue
			}
			if !found || b.W*b.H < bestBox.W*bestBox.H {
				best, bestBox, found = w, b, true
			}
		}
		return best, bestBox, found
	}
	w, b, found := pick(front)
	if !found {
		w, b, found = pick(0)
	}
	if found {
		o.hover, o.hoverWin, o.hasHover = b, &w, true
		o.askControl(sp)
	}
}

// askControl asks the accessibility API what control is under the pointer,
// off the main thread, and shows it when the pointer is still there: the
// window list stops at windows, and a control is what a click should pick.
func (o *overlay) askControl(sp pt) {
	s := o.sess
	if !s.axOK || o.win == nil || o.hoverWin == nil || s.axBusy {
		return
	}
	if dist(sp, s.axPoint) < 1.5 {
		return // the pointer has not moved: the last answer still holds
	}
	if time.Since(s.axAt) < 60*time.Millisecond {
		return
	}
	s.axBusy, s.axAt, s.axPoint = true, time.Now(), sp
	x, y := int(round(sp.X)), int(round(sp.Y))
	win := o.win
	go func() {
		el, ok := ax.At(x, y)
		win.Update(func() {
			s.axBusy = false
			if o.win != win {
				return
			}
			if !ok || !o.ptrKnown || o.toScreen(o.ptr) != sp {
				return
			}
			o.showControl(el)
		})
	}()
}

// showControl puts the control the API found under the pointer on the hover
// highlight, when it is a part of the window that is there.
func (o *overlay) showControl(el ax.Element) {
	b := box{
		X: float32(el.Bounds.Min.X),
		Y: float32(el.Bounds.Min.Y),
		W: float32(el.Bounds.Dx()),
		H: float32(el.Bounds.Dy()),
	}
	if b.empty() || !o.hover.contains(b.center()) {
		return
	}
	if b.W*b.H >= o.hover.W*o.hover.H*0.98 {
		return // the whole window: nothing more than what a click picks
	}
	// The window redraws with the answer when Update returns from it.
	o.hoverCtrl, o.ctrlLabel = b, el.Name()
}

// controlUnder returns the control at a point of the screen, asking the
// accessibility API now: a click picks it before the pointer had time to
// look it up in the background.
func (o *overlay) controlUnder(sp pt) (box, string, bool) {
	if !o.sess.axOK {
		return box{}, "", false
	}
	el, ok := ax.At(int(round(sp.X)), int(round(sp.Y)))
	if !ok {
		return box{}, "", false
	}
	b := box{
		X: float32(el.Bounds.Min.X),
		Y: float32(el.Bounds.Min.Y),
		W: float32(el.Bounds.Dx()),
		H: float32(el.Bounds.Dy()),
	}
	if b.empty() || !o.hover.contains(b.center()) || b.W*b.H >= o.hover.W*o.hover.H*0.98 {
		return box{}, "", false
	}
	return b, el.Name(), true
}

// draggedRegion returns the region a drag from start to end draws: a plain
// box, a square with Shift, and one from the start point outward with Alt.
func draggedRegion(start, end pt, mods ui.Modifiers) box {
	if mods&ui.Alt != 0 {
		d := pt{X: end.X - start.X, Y: end.Y - start.Y}
		start = pt{X: start.X - d.X, Y: start.Y - d.Y}
	}
	b := boxBetween(start, end)
	if mods&ui.Shift != 0 {
		// The longer side wins, so that the region grows under the pointer.
		side := max(b.W, b.H)
		if end.X < start.X {
			b.X = start.X - side
		}
		if end.Y < start.Y {
			b.Y = start.Y - side
		}
		b.W, b.H = side, side
	}
	return b
}

// keepAspect returns the selection a grip drag of orig by handle makes, at
// the shape of orig: the corner opposite the grip stays where it is.
func keepAspect(orig, next box, h handle) box {
	if orig.W < 1 || orig.H < 1 {
		return next
	}
	ratio := orig.W / orig.H
	switch h {
	case handleNW:
		next.H = next.W / ratio
		next.Y = orig.maxY() - next.H
	case handleNE:
		next.H = next.W / ratio
		next.Y = orig.maxY() - next.H
	case handleSW:
		next.H = next.W / ratio
	case handleSE:
		next.H = next.W / ratio
	case handleE:
		next.H = next.W / ratio
	case handleW:
		next.H = next.W / ratio
		next.X = orig.maxX() - next.W
		next.Y = orig.maxY() - next.H
	case handleS:
		next.W = next.H * ratio
	case handleN:
		next.W = next.H * ratio
		next.Y = orig.maxY() - next.H
	}
	return next
}

// dist returns how far apart two points are.
func dist(a, b pt) float32 {
	return float32(math.Hypot(float64(b.X-a.X), float64(b.Y-a.Y)))
}

// press starts what the pointer does: a selection, its move or resize, an
// annotation, or a text.
func (o *overlay) press(ev ui.InputEvent) {
	if o.text != nil {
		o.commitText()
		return
	}
	sp := o.toScreen(o.ptr)
	right := ev.Button == 1
	if right {
		o.cancel()
		return
	}
	inside := o.hasSel && o.sel.contains(sp)

	if !o.hasSel || !inside {
		// A new selection, from here: the window under the first click
		// is what a click without a drag picks.
		if o.hasSel && !inside {
			o.resetSelection()
		}
		o.trackWindow()
		o.mode = modeDragSel
		o.drag.start = sp
		o.sel = box{X: sp.X, Y: sp.Y}
		o.guides = nil
		return
	}

	if h := selectionHandle(o.sel, sp); h != handleNone {
		o.mode = modeResizeSel
		o.handle = h
		o.drag.start = sp
		o.drag.sel = o.sel
		return
	}

	if o.tool == toolSelect {
		// A double click on a text changes it, and one elsewhere inside the
		// selection copies, as Snipaste does.
		hitAnnot := o.annots.lastAt(sp)
		if ev.Clicks >= 2 {
			if hitAnnot >= 0 && o.annots.list[hitAnnot].tool == toolText {
				o.editText(hitAnnot)
				return
			}
			o.copyAndClose()
			return
		}
		// A drag that starts on the grip above an annotation turns it around
		// its center; one that starts on the annotation moves it; one that
		// starts on the rest of the selection moves the selection.
		if i := o.gripAt(sp); i >= 0 {
			o.startRotate(i, sp)
			return
		}
		if hitAnnot >= 0 {
			if ev.Mods&ui.Alt != 0 {
				o.startRotate(hitAnnot, sp)
				return
			}
			o.annots.begin()
			o.moving = hitAnnot
			o.drag.start = sp
			o.drag.annot = o.annots.list[hitAnnot]
			o.mode = modeMoveAnnot
			return
		}
		o.mode = modeMoveSel
		o.drag.start = sp
		o.drag.sel = o.sel
		return
	}
	if o.tool == toolEraser {
		if i := o.annots.lastAt(sp); i >= 0 {
			o.annots.removeAt(i)
		}
		o.mode = modeIdle
		return
	}
	if !o.tool.drawable() {
		return
	}
	if o.tool == toolText {
		o.text = &textEdit{pos: o.ptr, editing: -1}
		o.mode = modeText
		return
	}
	a := annot{tool: o.tool, color: o.color, width: o.width, from: sp, to: sp, fontSize: o.fontSize}
	switch o.tool {
	case toolPen, toolMarker:
		a.pts = []pt{sp}
	case toolNumber:
		a.num = o.annots.nextNumber()
	}
	o.cur = &a
	o.guides = nil
	o.mode = modeDraw
}

// startRotate begins turning the annotation at i around its center.
func (o *overlay) startRotate(i int, sp pt) {
	if i < 0 || i >= len(o.annots.list) {
		return
	}
	o.annots.begin()
	o.moving = i
	o.drag.annot = o.annots.list[i]
	o.drag.angle = angleTo(o.drag.annot.center(), sp)
	o.mode = modeRotateAnnot
}

// release finishes what the press began.
func (o *overlay) release(ev ui.InputEvent) {
	// Every overlay shows the same selection: all of them redraw once it
	// settles, with the toolbar that follows it.
	defer o.sess.refresh(nil)
	sp := o.toScreen(o.ptr)
	switch o.mode {
	case modeDragSel:
		b := boxBetween(o.drag.start, sp)
		if b.W < 3 || b.H < 3 {
			// A click rather than a drag: the control or the window under
			// it, if any, is what the user meant.
			o.mode = modeIdle
			if o.hasHover {
				o.sel = o.hover
				if !o.hoverCtrl.empty() {
					o.sel = o.hoverCtrl
				} else if ctrl, _, ok := o.controlUnder(sp); ok {
					o.sel = ctrl
				}
				o.sel = o.sel.clamp(o.sess.area())
				o.hasSel = true
				o.tool = toolSelect
				o.trackWindow()
				return
			}
			o.sel = box{}
			o.hasSel = false
			return
		}
		// Finish with the same constrained geometry the drag preview showed.
		// A plain box here used to discard Shift, Alt and snapping on release.
		o.dragging()
		o.hasSel = true
		o.mode = modeIdle
		o.tool = toolSelect
		o.guides = nil
	case modeMoveSel, modeResizeSel, modeMoveAnnot, modeRotateAnnot:
		if o.mode == modeMoveAnnot {
			// The pixels under a mosaic after a move are not the ones it
			// began on, so its picture is taken again where it is now.
			o.rebakeMosaic(o.moving)
		}
		o.mode = modeIdle
		o.moving = -1
		o.guides = nil
	case modeDraw:
		o.finishStroke()
		o.mode = modeIdle
		o.guides = nil
	}
}

// finishStroke commits the annotation being drawn.
func (o *overlay) finishStroke() {
	a := o.cur
	o.cur = nil
	if a == nil {
		return
	}
	switch a.tool {
	case toolPen, toolMarker:
		if len(a.pts) < 2 {
			// A dot: a short stroke, so that it shows.
			a.pts = append(a.pts, pt{X: a.pts[0].X + 0.5, Y: a.pts[0].Y + 0.5})
		}
	case toolNumber:
		// A click is enough for a badge.
	case toolMosaic:
		if a.mosaic = o.bakeMosaic(a); a.mosaic == nil {
			return
		}
	case toolRect:
		if abs(a.to.X-a.from.X) < 3 || abs(a.to.Y-a.from.Y) < 3 {
			return
		}
		if o.corner > 0 {
			a.radius = min(o.corner, min(abs(a.to.X-a.from.X), abs(a.to.Y-a.from.Y))/2)
		}
	default:
		if abs(a.to.X-a.from.X) < 3 || abs(a.to.Y-a.from.Y) < 3 {
			if a.tool == toolEllipse {
				return
			}
			if dist(a.from, a.to) < 4 {
				return
			}
		}
	}
	o.annots.add(*a)
}

// rebakeMosaic bakes the mosaic annotation at i again where it is now, after
// it was moved: it covers other pixels than the ones it began on.
func (o *overlay) rebakeMosaic(i int) {
	if i < 0 || i >= len(o.annots.list) {
		return
	}
	a := &o.annots.list[i]
	if a.tool != toolMosaic {
		return
	}
	if b := o.bakeMosaic(a); b != nil {
		a.mosaic = b
	}
}

// bakeMosaic renders the region of a mosaic annotation blocky, from the
// frozen pictures of the displays it covers.
func (o *overlay) bakeMosaic(a *annot) *ui.Bitmap {
	r := boxBetween(a.from, a.to)
	if r.W < 2 || r.H < 2 {
		return nil
	}
	scale := o.shot.Display.Scale
	if scale <= 0 {
		scale = 1
	}
	img := o.sess.compose(r, scale)
	if img == nil {
		return nil
	}
	return pixelate(img, img.Bounds(), o.block)
}

// rotationGripGap is how far above an annotation its turning grip sits.
const rotationGripGap = 22

// rotationGrip returns the middle of the grip that turns an annotation, in
// screen points, turned with the annotation it belongs to.
func rotationGrip(a annot) pt {
	b := a.localBounds()
	c := b.center()
	return rotated(pt{X: c.X, Y: b.Y - rotationGripGap}, c, a.rot)
}

// gripAt returns the annotation whose turning grip is under p, -1 for none.
func (o *overlay) gripAt(p pt) int {
	for i := len(o.annots.list) - 1; i >= 0; i-- {
		if dist(p, rotationGrip(o.annots.list[i])) <= 11 {
			return i
		}
	}
	return -1
}

// paintRotationGrip draws the grip that turns the annotation under the
// pointer, and the line that ties it to the annotation.
func (o *overlay) paintRotationGrip(p *ui.Painter, origin pt) {
	sp := o.toScreen(o.ptr)
	i := o.annots.lastAt(sp)
	if i < 0 {
		i = o.gripAt(sp)
	}
	if i < 0 {
		return
	}
	a := o.annots.list[i]
	b := a.localBounds()
	c := b.center()
	top := rotated(pt{X: c.X, Y: b.Y}, c, a.rot)
	grip := rotationGrip(a)
	from, to := o.toView(top), o.toView(grip)
	p.StrokePolyline([][2]float32{{from.X, from.Y}, {to.X, to.Y}}, 1, ui.RGBA(10, 132, 255, 0.9))
	r := ui.Rect{X: to.X - 9, Y: to.Y - 9, W: 18, H: 18}
	p.Fill(r, ui.RGBA(24, 24, 28, 0.95), 9)
	p.Stroke(r, accent, 9, 1)
	paintIconSized(p, insetRect(r, 4), iconRotate, ui.RGBA(255, 255, 255, 0.95), 11)
}

// selectionHandle returns the grip of the selection a pointer at p holds.
func selectionHandle(sel box, p pt) handle {
	const reach = 7
	near := func(v, edge float32) bool { return abs(v-edge) <= reach }
	if !sel.inset(-reach).contains(p) {
		return handleNone
	}
	left, right := near(p.X, sel.X), near(p.X, sel.maxX())
	top, bottom := near(p.Y, sel.Y), near(p.Y, sel.maxY())
	switch {
	case left && top:
		return handleNW
	case right && top:
		return handleNE
	case left && bottom:
		return handleSW
	case right && bottom:
		return handleSE
	case top:
		return handleN
	case bottom:
		return handleS
	case left:
		return handleW
	case right:
		return handleE
	}
	return handleNone
}

// resizeSelection drags the grip h of the selection sel to p, and returns
// the selection that leaves, flipped rather than inside out.
func resizeSelection(sel box, h handle, p pt) box {
	b := sel
	switch h {
	case handleN:
		b.H = b.maxY() - p.Y
		b.Y = p.Y
	case handleS:
		b.H = p.Y - b.Y
	case handleW:
		b.W = b.maxX() - p.X
		b.X = p.X
	case handleE:
		b.W = p.X - b.X
	case handleNW:
		b.H = b.maxY() - p.Y
		b.Y = p.Y
		b.W = b.maxX() - p.X
		b.X = p.X
	case handleNE:
		b.H = b.maxY() - p.Y
		b.Y = p.Y
		b.W = p.X - b.X
	case handleSW:
		b.H = p.Y - b.Y
		b.W = b.maxX() - p.X
		b.X = p.X
	case handleSE:
		b.H = p.Y - b.Y
		b.W = p.X - b.X
	}
	if b.W < 0 {
		b.X, b.W = b.maxX(), -b.W
	}
	if b.H < 0 {
		b.Y, b.H = b.maxY(), -b.H
	}
	return b
}

// cancel goes back one step: the tool, the annotations, the selection, then
// the capture itself.
func (o *overlay) cancel() {
	switch {
	case o.text != nil:
		o.text = nil
		o.mode = modeIdle
		o.focus.Focus()
	case o.mode == modeDraw && o.cur != nil:
		o.cur = nil
		o.mode = modeIdle
	case o.tool != toolSelect:
		o.tool = toolSelect
	case o.hasSel:
		o.resetSelection()
	default:
		o.sess.close()
	}
}

// resetSelection drops the selection and its annotations. The undo brings
// both back: the annotations went with the selection.
func (o *overlay) resetSelection() {
	if len(o.annots.list) > 0 {
		o.annots.change(nil)
	}
	o.hasSel = false
	o.sel = box{}
	o.cur = nil
	o.mode = modeIdle
	o.tool = toolSelect
	o.guides = nil
	o.hoverCtrl, o.ctrlLabel = box{}, ""
}

// editText opens the editor on the text annotation at i.
func (o *overlay) editText(i int) {
	if i < 0 || i >= len(o.annots.list) {
		return
	}
	a := o.annots.list[i]
	o.text = &textEdit{pos: o.toView(a.from), value: a.text, editing: i}
	o.color = a.color
	o.fontSize = a.fontSize
	o.mode = modeText
	o.focus.Focus()
}

// commitText ends the text being typed, adding it as an annotation when it
// has anything to say.
func (o *overlay) commitText() {
	t := o.text
	o.text = nil
	o.mode = modeIdle
	o.focus.Focus()
	if t == nil {
		return
	}
	if t.editing >= 0 && t.editing < len(o.annots.list) {
		// The text that was there: changed in place, or gone when the user
		// emptied it.
		if t.value == "" {
			o.annots.removeAt(t.editing)
			return
		}
		o.annots.begin()
		o.annots.list[t.editing].text = t.value
		return
	}
	if t.value == "" {
		return
	}
	at := o.toScreen(t.pos)
	o.annots.add(annot{
		tool:     toolText,
		color:    o.color,
		width:    o.width,
		from:     at,
		to:       at,
		text:     t.value,
		fontSize: o.fontSize,
	})
}

// key handles a key of the capture.
func (o *overlay) key(ev ui.InputEvent) bool {
	if o.text != nil {
		switch ev.Key {
		case ui.KeyEscape:
			o.text = nil
			o.mode = modeIdle
			o.focus.Focus()
			return true
		case ui.KeyEnter:
			if ev.Mods&ui.Cmd != 0 {
				o.commitText()
				return true
			}
		}
		return false // let the text area have it
	}
	caps := ev.Mods&ui.Cmd != 0
	shift := ev.Mods&ui.Shift != 0

	switch ev.Key {
	case ui.KeyEscape:
		o.cancel()
		return true
	case ui.KeyEnter:
		if o.hasSel {
			o.copyAndClose()
		}
		return true
	case ui.KeyDelete, ui.KeyBackspace:
		if o.hasSel && o.annots.canUndo() {
			o.annots.undo()
		}
		return true
	case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
		if o.hasSel {
			o.nudge(ev.Key, caps, shift)
		}
		return true
	}
	if caps {
		switch ev.Key {
		case ui.KeyC:
			if o.hasSel {
				o.copyAndClose()
			}
			return true
		case ui.KeyS:
			if o.hasSel {
				o.saveAndClose()
			}
			return true
		case ui.KeyT:
			if o.hasSel {
				o.pinAndClose()
			}
			return true
		case ui.KeyR:
			if o.hasSel {
				o.recognize()
			}
			return true
		case ui.KeyZ:
			if shift {
				o.annots.redo()
			} else {
				o.annots.undo()
			}
			return true
		case ui.KeyA:
			o.selectAll()
			return true
		}
	}
	if o.hasSel {
		switch ev.Key {
		case ui.KeyR:
			o.tool = toolRect
		case ui.KeyO:
			o.tool = toolEllipse
		case ui.KeyA:
			o.tool = toolArrow
		case ui.KeyP:
			o.tool = toolPen
		case ui.KeyH:
			o.tool = toolMarker
		case ui.KeyT:
			o.tool = toolText
		case ui.KeyM:
			o.tool = toolMosaic
		case ui.KeyN:
			o.tool = toolNumber
		case ui.KeyE:
			o.tool = toolEraser
		case ui.KeyC:
			// The color under the pointer, as the loupe shows it.
			x, y := int(round(o.ptr.X+o.pos.X)), int(round(o.ptr.Y+o.pos.Y))
			r8, g8, b8, _ := o.shot.At(image.Pt(x, y))
			o.lastCopy = "#" + hex2(r8) + hex2(g8) + hex2(b8)
			o.flash("已复制颜色 " + o.lastCopy)
			mygo.Clipboard.WriteText(o.lastCopy)
			return true
		default:
			return true
		}
		return true
	}
	return true
}

// nudge moves or resizes the selection with the arrows: alone an arrow
// grows the selection toward the edge it points at, keeping the opposite
// one where it is, with Shift by ten points; with Command the selection
// moves that way instead.
func (o *overlay) nudge(key ui.Key, move, big bool) {
	step := float32(1)
	if big {
		step = 10
	}
	dx, dy := float32(0), float32(0)
	switch key {
	case ui.KeyLeft:
		dx = -step
	case ui.KeyRight:
		dx = step
	case ui.KeyUp:
		dy = -step
	case ui.KeyDown:
		dy = step
	}
	if move {
		o.sel = o.sel.shifted(dx, dy).clamp(o.sess.area())
		return
	}
	b := o.sel
	switch {
	case dx < 0:
		// The left edge goes further left.
		b.X += dx
		b.W -= dx
	case dx > 0:
		b.W += dx
	}
	switch {
	case dy < 0:
		b.Y += dy
		b.H -= dy
	case dy > 0:
		b.H += dy
	}
	if b.W >= 1 && b.H >= 1 {
		o.sel = b.clamp(o.sess.area())
	}
}

// selectAll selects the whole display the overlay shows.
func (o *overlay) selectAll() {
	o.sel = o.viewArea()
	o.hasSel = true
	o.mode = modeIdle
	o.tool = toolSelect
}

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

// round rounds to the nearest whole number.
func round(v float32) float64 { return math.Round(float64(v)) }

// itoa formats an int.
func itoa(v int) string { return strconv.Itoa(v) }

// hex2 formats a byte as two hexadecimal digits.
func hex2(v uint8) string {
	const digits = "0123456789ABCDEF"
	return string([]byte{digits[v>>4], digits[v&0xf]})
}
