package app

import (
	"image"
	"math"
	"os"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/screen"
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
	modeResizeAnnot
	modePolyline
	// modePanBoard moves a whiteboard under the pointer.
	modePanBoard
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
	mode mode
	// handle is the grip being dragged, when mode is modeResizeSel.
	handle handle
	drag   struct {
		// start is where the press began, in screen points; sel the
		// selection as it was, and annot the annotation as it was.
		start pt
		sel   box
		annot annot
		// angle is the direction the pointer began at, for a turn.
		angle     float32
		changed   bool
		duplicate bool
		grip      int
		precise   bool
		// pick is what the hover showed when the press began: a release
		// without a drag selects it, whatever the accessibility tree
		// answers afterwards.
		pick pickChoice
	}

	tool           tool
	color          ui.Color
	width          float32
	fontSize       float32
	textFamily     string
	manualTextSize bool
	sticker        stickerID
	block          int
	mosaic         mosaicShape
	dashed         bool
	blurStrength   int
	colors         [toolCount]ui.Color
	styles         [toolCount]toolStyleMemory
	swatches       [8]ui.Color
	// corner is the radius a new rectangle is drawn with.
	corner float32
	// snap aligns annotations and the selection with what is around them.
	snap     bool
	moreOpen bool

	// Full-image tiled watermark state for the current capture/project.
	watermarkOn        bool
	watermark          watermarkLayer
	wantWatermarkFocus bool

	numDrag      *numericDrag
	numScroll    *numericScroll
	numEdit      *numericEdit
	numEffect    *pendingNumericEffect
	numEffectSeq uint64

	annots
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
	sess *session
	win  *mygo.Window
	// shot is what the display showed as the capture began, and bmp its
	// bitmap, which the window draws and the export crops.
	shot  *screen.Shot
	bmp   *ui.Bitmap
	loupe *ui.Bitmap
	// pos is the window origin in points relative to the frozen display.
	pos pt
	// size is the window's size in points; frame is its requested bounds.
	size  image.Point
	frame image.Rectangle
	// ready tells that pos and size were measured from the window.
	ready bool

	// ptr is the pointer in the view's points, and mods the modifiers held
	// with it: Shift draws a square, Alt from the center.
	ptr             pt
	ptrKnown        bool
	precise         bool
	mods            ui.Modifiers
	penPressure     float32
	stopTabletInput func()
	tabletErase     *tabletEraseGesture

	// hover is the window under the pointer, in screen points, which a
	// click picks instead of dragging a region; control is the control in
	// it that the accessibility API found there.
	hover    box
	hoverWin *screen.Window
	hasHover bool
	control  *controlQuery

	// text is the text being typed, if any, in this window.
	text                          *textEdit
	textFontChoice, shownTextFont string
	textGrips                     [4]ui.Handle

	// Inline toolbar input state for the full-image watermark.
	wmInput        ui.Handle
	wmInputFocused bool
	wmBlurPending  bool

	// focus is the keyboard of the overlay's view, which the text being
	// typed takes for itself and gives back.
	focus ui.Handle

	tb toolbarLayout
	// boardStyleOpen shows the background panel of a whiteboard.
	boardStyleOpen bool
}

// textEdit is a text annotation being typed.
type textEdit struct {
	mark       annot
	value      string
	focus      ui.Handle
	manualSize bool
	// editing is the text annotation being changed, -1 for a new one.
	editing int
	// Finish on a fresh frame after the field has synchronized pending input.
	finishPending, finishReady bool
	afterAction                *tbItem
}

// newOverlay makes the overlay of a display, showing its frozen picture. The
// window comes with open, once every overlay of the capture is known: the
// first view of one asks the others where they are.
func newOverlay(s *session, shot screen.Shot, frame image.Rectangle) *overlay {
	return &overlay{
		editor: &s.editor,
		sess:   s,
		shot:   &shot,
		bmp:    ui.NewBitmap(shot.Image),
		frame:  frame,
		size:   frame.Size(),
		pos:    pt{X: float32(frame.Min.X - shot.Display.Bounds.Min.X), Y: float32(frame.Min.Y - shot.Display.Bounds.Min.Y)},
	}
}

func (o *overlay) loupeImage() *ui.Bitmap {
	if o.loupe == nil {
		view := *o.bmp
		o.loupe = view.Pixelated()
	}
	return o.loupe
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
	// Place the overlay explicitly instead of letting MyGo center it.
	placeCaptureWindow(o.win, mygo.Rectangle{X: frame.Min.X, Y: frame.Min.Y, Width: frame.Dx(), Height: frame.Dy()})
	o.stopTabletInput = bindTabletInput(o)
	o.win.Show()
	o.win.Focus()
}

// measure reads the actual window bounds to map between view and display points.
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
	// PINWELD_DEMO=1 PINWELD_CAPTURE_ON_START=1 go run .
	if mygo.IsDev() && os.Getenv("PINWELD_DEMO") != "" {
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
		a := annot{tool: t, color: palette[1], width: 3, from: pt{X: s.X + s.W*ax, Y: s.Y + s.H*ay}, to: pt{X: s.X + s.W*bx, Y: s.Y + s.H*by}}
		if f != nil {
			f(&a)
		}
		o.annots.list = append(o.annots.list, a)
	}
	mk(toolRect, 0.05, 0.08, 0.32, 0.36, func(a *annot) { a.data = cornerRadius(14) })
	mk(toolEllipse, 0.38, 0.06, 0.62, 0.34, func(a *annot) { a.color = palette[3] })
	mk(toolArrow, 0.66, 0.1, 0.92, 0.34, func(a *annot) { a.color = palette[0] })
	mk(toolText, 0.05, 0.45, 0, 0, func(a *annot) { a.data, a.color = textMark{value: "示例文字 Example", size: 22}, palette[4] })
	mk(toolNumber, 0.4, 0.42, 0, 0, func(a *annot) { a.data = badgeNumber(1) })
	mk(toolPen, 0.05, 0.75, 0, 0, func(a *annot) {
		for i := 0; i < 12; i++ {
			a.data = append(a.points(), pt{X: a.from.X + float32(i)*18, Y: a.from.Y - float32(i%3)*12})
		}
	})
	mk(toolMarker, 0.5, 0.8, 0, 0, func(a *annot) {
		a.color = palette[2]
		for i := 0; i < 10; i++ {
			a.data = append(a.points(), pt{X: a.from.X + float32(i)*16, Y: a.from.Y})
		}
	})
	mk(toolMosaic, 0.72, 0.42, 0.95, 0.75, func(a *annot) {
		startMosaic(o.sess, a)
		finishMosaic(o.sess, a)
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
	if o.sess.project != nil {
		return o.sess.project.size
	}
	origin := o.origin()
	return box{X: origin.X, Y: origin.Y, W: float32(o.size.X), H: float32(o.size.Y)}
}

// toScreen converts a point of the view to screen points.
func (o *overlay) toScreen(p pt) pt {
	if o.sess.project != nil {
		frame, zoom := o.projectViewport()
		return pt{X: (p.X - frame.X) / zoom, Y: (p.Y - frame.Y) / zoom}
	}
	origin := o.origin()
	return pt{X: p.X + origin.X, Y: p.Y + origin.Y}
}

// toView converts a point of the screen to the view's points.
func (o *overlay) toView(p pt) pt {
	if o.sess.project != nil {
		frame, zoom := o.projectViewport()
		return pt{X: frame.X + p.X*zoom, Y: frame.Y + p.Y*zoom}
	}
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
	if o.sess.project != nil {
		pos := o.toView(pt{X: b.X, Y: b.Y})
		_, zoom := o.projectViewport()
		return box{X: pos.X, Y: pos.Y, W: b.W * zoom, H: b.H * zoom}
	}
	origin := o.origin()
	return b.shifted(-origin.X, -origin.Y)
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
