package app

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// tool is what the pointer draws in the selection.
type tool int

const (
	// toolSelect moves the selection and its handles instead of drawing.
	toolSelect tool = iota
	toolRect
	toolEllipse
	toolArrow
	toolPen
	toolMarker
	toolText
	toolMosaic
	toolNumber
	toolEraser
	toolLine
	toolPolyline
	toolBlur
	toolLens
	toolSticker
	toolWatermark
	toolRepair
	toolRedact
	// toolImage is a picture on a whiteboard: pasted, dropped or chosen from
	// disk, then moved, stretched and turned like any other object.
	toolImage
	toolCount
)

// drawable reports whether a tool draws annotations, which need the
// selection and show its options.
func (t tool) drawable() bool {
	return t != toolSelect && t != toolEraser && t != toolRedact && t != toolImage
}

func (t tool) textTool() bool { return t == toolText || t == toolWatermark }

// copyable reports whether an annotation of the tool can be duplicated: the
// ones that paint a picture of where they sit would paste that picture
// somewhere it no longer holds.
func (t tool) copyable() bool { return t != toolLens && t != toolRepair }

// label names a tool for tooltips and assistive technology.
func (t tool) label() string {
	switch t {
	case toolRect:
		return "矩形"
	case toolEllipse:
		return "椭圆"
	case toolArrow:
		return "箭头"
	case toolPen:
		return "画笔"
	case toolMarker:
		return "记号笔"
	case toolText:
		return "文字"
	case toolMosaic:
		return "马赛克"
	case toolNumber:
		return "序号"
	case toolEraser:
		return "橡皮擦"
	case toolLine:
		return "直线"
	case toolPolyline:
		return "折线"
	case toolBlur:
		return "模糊"
	case toolLens:
		return "局部放大"
	case toolSticker:
		return "贴纸"
	case toolWatermark:
		return "文字水印"
	case toolRepair:
		return "智能擦除"
	case toolRedact:
		return "隐私遮挡"
	case toolImage:
		return "图片"
	}
	return "选择"
}

// annot is one annotation, in the display's points.
type annot struct {
	tool   tool
	color  ui.Color
	width  float32
	from   pt
	to     pt
	rot    float32
	data   any
	dashed bool
}

type textMark struct {
	value  string
	size   float32
	family string
	boxed  bool
	layout *boxTextLayout
}

type mosaicShape uint8

const (
	mosaicBox mosaicShape = iota
	mosaicBrush
)

const mosaicBrushWidth = 24

type mosaicMark struct {
	bitmap *ui.Bitmap
	pixels *image.RGBA
	block  int
	points strokePoints
}

func (m mosaicMark) withPixels(pixels *image.RGBA, sharp bool) mosaicMark {
	m.pixels, m.bitmap = pixels, nil
	if pixels != nil {
		m.bitmap = ui.NewBitmap(pixels)
		if sharp {
			m.bitmap.Pixelated()
		}
	}
	return m
}

// imageMark is a picture shown in the box its annotation covers. pixels are
// kept for saving and for rendering without a screen, bitmap is what the
// windows draw.
type imageMark struct {
	pixels *image.RGBA
	bitmap *ui.Bitmap
}

// withBitmap returns the mark ready to draw, making its bitmap once.
func (m imageMark) withBitmap() imageMark {
	if m.bitmap == nil && m.pixels != nil {
		m.bitmap = ui.NewBitmap(m.pixels)
	}
	return m
}

// size returns the picture's own size in pixels.
func (m imageMark) size() image.Point {
	if m.pixels == nil {
		return image.Point{}
	}
	return m.pixels.Bounds().Size()
}

type strokePoints []pt
type badgeNumber int
type cornerRadius float32

func (a annot) points() strokePoints {
	switch mark := a.data.(type) {
	case penStroke:
		return mark.points
	case strokePoints:
		return mark
	default:
		return nil
	}
}

func (a *annot) setPoints(points strokePoints) {
	if mark, ok := a.data.(penStroke); ok {
		mark.points, mark.ink = points, nil
		a.data = mark
	} else {
		a.data = points
	}
}

func (a annot) text() textMark     { text, _ := a.data.(textMark); return text }
func (a annot) number() int        { number, _ := a.data.(badgeNumber); return int(number) }
func (a annot) mosaic() mosaicMark { mosaic, _ := a.data.(mosaicMark); return mosaic }
func (a annot) radius() float32    { radius, _ := a.data.(cornerRadius); return float32(radius) }
func (a annot) image() imageMark   { image, _ := a.data.(imageMark); return image }

func (a annot) mosaicArea() box {
	if points := a.mosaic().points; len(points) != 0 {
		return pointsBox(points).grow(mosaicBrushWidth / 2)
	}
	return boxBetween(a.from, a.to)
}

// annotKind is what annotations of one tool do: the room they take, whether
// the pointer is on them, and how they are drawn. localBounds gets the pad
// the stroke needs; hit gets how near the pointer counts as on; paint gets
// the origin of the view, in display points.
type annotKind struct {
	localBounds func(a annot, pad float32) box
	hit         func(a annot, p pt, reach float32) bool
	paint       func(a annot, p *ui.Painter, ox, oy float32)
	start       func(*session, *annot)
	drag        func(*session, *annot, pt)
	snapEnd     bool
	finish      func(*session, *annot) bool
}

// annotKinds is the behaviour of each tool, by its number: one place for the
// room a tool's annotations take, what the pointer finds on them, and how
// they are drawn.
var annotKinds = [toolCount]annotKind{
	toolRect:      {localBounds: boxBounds, hit: hitRectFrame, paint: paintRect, drag: dragExtent, snapEnd: true, finish: finishRect},
	toolEllipse:   {localBounds: boxBounds, hit: hitEllipse, paint: paintEllipse, drag: dragExtent, snapEnd: true, finish: finishArea},
	toolArrow:     {localBounds: boxBounds, hit: hitArrow, paint: paintArrow, drag: dragExtent, snapEnd: true, finish: finishArrow},
	toolPen:       {localBounds: pointsBounds, hit: hitStroke, paint: paintPen, start: startFreehand, drag: dragFreehand, finish: finishFreehand},
	toolMarker:    {localBounds: pointsBounds, hit: hitStroke, paint: paintMarker, start: startFreehand, drag: dragFreehand, finish: finishFreehand},
	toolText:      {localBounds: textBounds, hit: hitText, paint: paintText, drag: dragTextBox},
	toolMosaic:    {localBounds: mosaicBounds, hit: hitMosaic, paint: paintMosaic, start: startMosaic, drag: dragMosaic, snapEnd: true, finish: finishMosaic},
	toolNumber:    {localBounds: badgeBounds, hit: hitBadge, paint: paintNumber, start: startBadge},
	toolLine:      {localBounds: boxBounds, hit: hitArrow, paint: paintLine, drag: dragExtent, snapEnd: true, finish: finishArrow},
	toolPolyline:  {localBounds: pointsBounds, hit: hitStroke, paint: paintPolyline, snapEnd: true},
	toolBlur:      {localBounds: mosaicBounds, hit: hitMosaic, paint: paintMosaic, start: startBlur, drag: dragExtent, snapEnd: true, finish: finishArea},
	toolLens:      {localBounds: boxBounds, hit: hitEllipse, paint: paintLens, drag: dragExtent, finish: finishLens},
	toolSticker:   {localBounds: boxBounds, hit: hitSticker, paint: paintSticker, start: startSticker, drag: dragExtent, finish: finishSticker},
	toolWatermark: {localBounds: textBounds, hit: hitText, paint: paintText},
	toolRepair:    {localBounds: boxBounds, hit: noHit, paint: paintRepair, drag: dragExtent},
	toolRedact:    {localBounds: boxBounds, hit: hitRedact, paint: paintRedaction, drag: dragExtent, finish: finishArea},
	toolImage:     {localBounds: imageBounds, hit: hitImage, paint: paintImage},
}

// kind returns what the annotation's tool does. A tool without annotations
// takes the room of a plain box, which nothing finds and nothing draws.
func (a annot) kind() annotKind {
	if int(a.tool) >= 0 && int(a.tool) < len(annotKinds) {
		if k := annotKinds[a.tool]; k.paint != nil {
			return k
		}
	}
	return annotKind{localBounds: boxBounds, hit: noHit, paint: noPaint}
}

// localBounds returns the box an annotation covers before it is turned,
// with room for its stroke.
func (a annot) localBounds() box {
	return a.kind().localBounds(a, a.width/2+2)
}

// bounds returns the box an annotation covers, turned as it is drawn.
func (a annot) bounds() box {
	b := a.localBounds()
	if a.rot == 0 {
		return b
	}
	return rotatedBox(b, b.center(), a.rot)
}

// center is the point an annotation turns around: the middle of what it
// covers before it is turned.
func (a annot) center() pt { return a.localBounds().center() }

// hit reports whether p is on the annotation, within reach of the pointer.
func (a annot) hit(p pt) bool {
	if a.rot != 0 {
		// Look for the point where the annotation keeps it, turned back.
		p = rotated(p, a.center(), -a.rot)
	}
	reach := max(a.width, 4) + 6
	return a.kind().hit(a, p, reach)
}

// moved returns the annotation shifted by (dx, dy) points.
func (a annot) moved(dx, dy float32) annot {
	a.from = pt{X: a.from.X + dx, Y: a.from.Y + dy}
	a.to = pt{X: a.to.X + dx, Y: a.to.Y + dy}
	if points := a.points(); len(points) > 0 {
		a.setPoints(points.shifted(dx, dy))
	} else if mark := a.mosaic(); len(mark.points) > 0 {
		mark.points = mark.points.shifted(dx, dy)
		a.data = mark
	}
	return a
}

func (points strokePoints) shifted(dx, dy float32) strokePoints {
	next := slices.Clone(points)
	for i, point := range next {
		next[i] = pt{X: point.X + dx, Y: point.Y + dy}
	}
	return next
}

// badgeRadius is the radius of a number badge of the given stroke width.
func badgeRadius(width float32) float32 { return 9 + width }

// paint draws an annotation with the painter of the view, whose origin,
// (ox, oy) in display points, is its top-left corner.
func (a annot) paint(p *ui.Painter, ox, oy float32) {
	if a.rot == 0 {
		a.paintShape(p, ox, oy)
		return
	}
	// Turn the drawing around its center, where the window shows it.
	c := a.center()
	p.Transform(ui.Rotation(a.rot), c.X-ox, c.Y-oy, func() { a.paintShape(p, ox, oy) })
}

// paintShape draws the annotation as it is before it is turned.
func (a annot) paintShape(p *ui.Painter, ox, oy float32) {
	a.kind().paint(a, p, ox, oy)
}

// The room each kind of annotation takes.

// boxBounds is the room a box-shaped annotation takes, with its stroke's pad.
func boxBounds(a annot, pad float32) box {
	b := boxBetween(a.from, a.to)
	return box{X: b.X - pad, Y: b.Y - pad, W: b.W + 2*pad, H: b.H + 2*pad}
}

// pointsBounds is the room a stroke takes, with its stroke's pad.
func pointsBounds(a annot, pad float32) box { return pointsBox(a.points()).grow(pad) }

func mosaicBounds(a annot, pad float32) box { return a.mosaicArea().grow(pad) }

// imageBounds is the exact box a picture fills: its frame is its room, so
// the selection and the grips sit on the picture's edge.
func imageBounds(a annot, _ float32) box { return boxBetween(a.from, a.to) }

// badgeBounds is the room a badge takes, its circle and its stroke's pad.
func badgeBounds(a annot, pad float32) box {
	c := a.from
	r := badgeRadius(a.width)
	return box{X: c.X - r - pad, Y: c.Y - r - pad, W: 2 * (r + pad), H: 2 * (r + pad)}
}

// textBounds is the room a text takes, its lines and its stroke's pad.
func textBounds(a annot, pad float32) box {
	text := a.text()
	if text.boxed {
		bounds := boxBetween(a.from, a.to)
		if layout := text.layout; layout != nil {
			bounds.W = max(bounds.W, layout.width+2*textBoxInset)
			bounds.H = max(bounds.H, layout.height+2*textBoxInset)
		}
		return bounds
	}
	lines := strings.Split(text.value, "\n")
	w := float32(0)
	for _, l := range lines {
		width := textWidth(l, text.size)
		if text.family != "" {
			width, _ = ui.ShapeText(l, ui.Font{Family: text.family, Size: text.size}, 0).Size()
		}
		w = max(w, width)
	}
	return box{X: a.from.X - pad, Y: a.from.Y - pad, W: w + 2*pad, H: float32(len(lines))*text.size*1.35 + 2*pad}
}

// What the pointer finds on each kind of annotation.

func noHit(a annot, p pt, reach float32) bool { return false }

// hitText and hitBadge find the whole of what the text and the badge take,
// the room localBounds gives them.

func hitText(a annot, p pt, reach float32) bool {
	return textBounds(a, a.width/2+2).contains(p)
}

func hitBadge(a annot, p pt, reach float32) bool {
	return badgeBounds(a, a.width/2+2).contains(p)
}

// hitRectFrame finds the frame of a rectangle alone: the part it encloses
// belongs to what it shows, which is what a drag there moves.
func hitRectFrame(a annot, p pt, reach float32) bool {
	b := boxBetween(a.from, a.to)
	if !b.inset(-reach).contains(p) {
		return false
	}
	nearX := abs(p.X-b.X) <= reach || abs(p.X-b.maxX()) <= reach
	nearY := abs(p.Y-b.Y) <= reach || abs(p.Y-b.maxY()) <= reach
	return nearX || nearY
}

func hitEllipse(a annot, p pt, reach float32) bool {
	b := boxBetween(a.from, a.to)
	if !b.inset(-reach).contains(p) {
		return false
	}
	rx, ry := b.W/2, b.H/2
	if rx < 1 || ry < 1 {
		return true
	}
	nx := float64((p.X - b.center().X) / rx)
	ny := float64((p.Y - b.center().Y) / ry)
	// How far the point lies from the curve, in points.
	d := abs(float32(math.Sqrt(nx*nx+ny*ny))-1) * min(rx, ry)
	return d <= reach
}

// hitRedact finds a privacy mask across the whole block it paints: the block
// is what it hides, so any point on it belongs to the mask.
func hitRedact(a annot, p pt, _ float32) bool {
	return boxBetween(a.from, a.to).inset(-2).contains(p)
}

// hitImage finds the whole picture, as a picture is taken by any point on it.
func hitImage(a annot, p pt, _ float32) bool {
	return boxBetween(a.from, a.to).contains(p)
}

func hitMosaic(a annot, p pt, _ float32) bool {
	points := a.mosaic().points
	if len(points) == 0 {
		return a.mosaicArea().grow(2).contains(p)
	}
	const reach = mosaicBrushWidth/2 + 2
	if dist(p, points[0]) <= reach {
		return true
	}
	for i := 1; i < len(points); i++ {
		if distToSegment(p, points[i-1], points[i]) <= reach {
			return true
		}
	}
	return false
}

func hitArrow(a annot, p pt, reach float32) bool {
	return distToSegment(p, a.from, a.to) <= reach
}

func hitStroke(a annot, p pt, reach float32) bool {
	points := a.points()
	if len(points) == 1 {
		return dist(p, points[0]) <= reach
	}
	for i := 1; i < len(points); i++ {
		if distToSegment(p, points[i-1], points[i]) <= reach {
			return true
		}
	}
	return false
}

// How each kind of annotation is drawn.

func noPaint(a annot, p *ui.Painter, ox, oy float32) {}

func paintRect(a annot, p *ui.Painter, ox, oy float32) {
	x1, y1 := a.from.X-ox, a.from.Y-oy
	x2, y2 := a.to.X-ox, a.to.Y-oy
	rect := ui.Rect{X: min(x1, x2), Y: min(y1, y2), W: abs(x2 - x1), H: abs(y2 - y1)}
	if a.dashed {
		p.StrokeDashed(rect, a.color, a.radius(), a.width)
	} else {
		p.Stroke(rect, a.color, a.radius(), a.width)
	}
}

func paintEllipse(a annot, p *ui.Painter, ox, oy float32) {
	x1, y1 := a.from.X-ox, a.from.Y-oy
	x2, y2 := a.to.X-ox, a.to.Y-oy
	b := boxBetween(pt{X: x1, Y: y1}, pt{X: x2, Y: y2})
	if a.dashed {
		center := b.center()
		steps := min(max(int((b.W+b.H)/4), 24), 2048)
		points := make([][2]float32, steps+1)
		for index := range points {
			angle := float64(index) * 2 * math.Pi / float64(steps)
			points[index] = [2]float32{center.X + b.W/2*float32(math.Cos(angle)), center.Y + b.H/2*float32(math.Sin(angle))}
		}
		strokeAnnotation(p, a, points)
		return
	}
	p.StrokePath(ellipsePath(b), a.width, a.color)
}

func paintArrow(a annot, p *ui.Painter, ox, oy float32) {
	x1, y1 := a.from.X-ox, a.from.Y-oy
	x2, y2 := a.to.X-ox, a.to.Y-oy
	size := max(11+a.width*1.6, 12)
	left, right, base := arrowHead(pt{X: x1, Y: y1}, pt{X: x2, Y: y2}, size)
	strokeAnnotation(p, a, [][2]float32{{x1, y1}, {base.X, base.Y}})
	head := &ui.Path{}
	head.MoveTo(x2, y2).LineTo(left.X, left.Y).LineTo(right.X, right.Y).Close()
	p.FillPath(head, a.color)
}

func paintImage(a annot, p *ui.Painter, ox, oy float32) {
	mark := a.image().withBitmap()
	if mark.bitmap == nil {
		return
	}
	b := boxBetween(a.from, a.to).shifted(-ox, -oy)
	if b.W < 1 || b.H < 1 {
		return
	}
	p.Image(mark.bitmap, b.rect(), ui.FillBox)
}

func paintPen(a annot, p *ui.Painter, ox, oy float32) {
	if pen, ok := a.data.(penStroke); ok {
		path := pen.outline(a.width, a.dashed)
		if ox == 0 && oy == 0 {
			p.FillPath(path, a.color)
		} else {
			p.Transform(ui.Translation(-ox, -oy), 0, 0, func() { p.FillPath(path, a.color) })
		}
		return
	}
	strokeAnnotation(p, a, points2(a.points(), ox, oy))
}

func paintMarker(a annot, p *ui.Painter, ox, oy float32) {
	a.width *= 4
	a.color = a.color.Alpha(0.35)
	paintPen(a, p, ox, oy)
}

func paintText(a annot, p *ui.Painter, ox, oy float32) {
	text := a.text()
	if a.color.A == 0 {
		return
	}
	thin := ui.RGBA(0, 0, 0, 0.35).Alpha(float32(a.color.A) / 255)
	if text.boxed {
		text.layout.paint(p, boxBetween(a.from, a.to).shifted(-ox, -oy), a.color, thin)
		return
	}
	x1, y1 := a.from.X-ox, a.from.Y-oy
	for i, line := range strings.Split(text.value, "\n") {
		y := y1 + float32(i)*text.size*1.35
		if text.family == "" {
			p.Text(x1+1, y+1, line, text.size, thin)
			p.Text(x1, y, line, text.size, a.color)
		} else {
			p.RichText(x1+1, y+1, 0, ui.Span{Text: line, Font: text.family, Size: text.size, Color: thin})
			p.RichText(x1, y, 0, ui.Span{Text: line, Font: text.family, Size: text.size, Color: a.color})
		}
	}
}

func paintMosaic(a annot, p *ui.Painter, ox, oy float32) {
	mark := a.mosaic()
	if mark.bitmap == nil {
		return
	}
	bounds := a.mosaicArea().shifted(-ox, -oy).rect()
	draw := func() { p.ImageRegion(mark.bitmap, ui.Rect{}, bounds, ui.ImageOptions{}) }
	if len(mark.points) == 0 {
		draw()
		return
	}
	p.ClipPath(mosaicBrushPath(mark.points, ox, oy), draw)
}

func mosaicBrushPath(points strokePoints, ox, oy float32) *ui.Path {
	const radius = mosaicBrushWidth / 2
	path := &ui.Path{}
	for i, point := range points {
		x, y := point.X-ox, point.Y-oy
		path.Circle(x, y, radius)
		if i == 0 {
			continue
		}
		prev := points[i-1]
		length := dist(prev, point)
		if length == 0 {
			continue
		}
		px, py := prev.X-ox, prev.Y-oy
		nx, ny := (py-y)*radius/length, (x-px)*radius/length
		path.MoveTo(px-nx, py-ny).LineTo(x-nx, y-ny).LineTo(x+nx, y+ny).LineTo(px+nx, py+ny).Close()
	}
	return path
}

func paintNumber(a annot, p *ui.Painter, ox, oy float32) {
	x1, y1 := a.from.X-ox, a.from.Y-oy
	r := badgeRadius(a.width)
	p.Fill(ui.Rect{X: x1 - r, Y: y1 - r, W: 2 * r, H: 2 * r}, a.color, r)
	label := fmt.Sprint(a.number())
	tw, th := p.MeasureText(0, ui.Span{Text: label, Size: r * 1.15, Weight: 600, Color: ui.RGBA(255, 255, 255, 1)})
	p.Text(x1-tw/2, y1-th/2, label, r*1.15, ui.Color{R: 255, G: 255, B: 255, A: a.color.A})
}

func paintLine(a annot, p *ui.Painter, ox, oy float32) {
	strokeAnnotation(p, a, [][2]float32{{a.from.X - ox, a.from.Y - oy}, {a.to.X - ox, a.to.Y - oy}})
}

func paintPolyline(a annot, p *ui.Painter, ox, oy float32) {
	points := points2(a.points(), ox, oy)
	if len(points) > 0 && a.to != a.points()[len(points)-1] {
		points = append(points, [2]float32{a.to.X - ox, a.to.Y - oy})
	}
	strokeAnnotation(p, a, points)
}

func strokeAnnotation(p *ui.Painter, a annot, points [][2]float32) {
	if len(points) < 2 {
		return
	}
	if !a.dashed {
		p.StrokePolyline(points, a.width, a.color)
		return
	}
	paintDashedStroke(a.width, points, nil, func(points [][2]float32, _ []float32) {
		p.StrokePolyline(points, a.width, a.color)
	})
}

func paintDashedStroke(width float32, points [][2]float32, pressure []float32, paint func([][2]float32, []float32)) {
	dash, gap := max(5, width*3), max(4, width*2)
	remaining, drawing := dash, true
	var chunk [][2]float32
	var samples []float32
	for index := 1; index < len(points); index++ {
		from, to := points[index-1], points[index]
		dx, dy := to[0]-from[0], to[1]-from[1]
		length := float32(math.Hypot(float64(dx), float64(dy)))
		appendAt := func(fraction float32) {
			chunk = append(chunk, [2]float32{from[0] + dx*fraction, from[1] + dy*fraction})
			if len(pressure) > 0 {
				start, end := pressure[index-1], pressure[index]
				samples = append(samples, start+(end-start)*fraction)
			}
		}
		for offset := float32(0); offset < length; {
			step := min(remaining, length-offset)
			if drawing {
				if len(chunk) == 0 {
					appendAt(offset / length)
				}
				appendAt((offset + step) / length)
			}
			offset += step
			remaining -= step
			if remaining < 0.001 {
				if drawing {
					paint(chunk, samples)
					chunk, samples = chunk[:0], samples[:0]
					remaining = gap
				} else {
					remaining = dash
				}
				drawing = !drawing
			}
		}
	}
	if len(chunk) > 1 {
		paint(chunk, samples)
	}
}

// points2 converts stroke points to the painter's coordinates.
func points2(pts []pt, ox, oy float32) [][2]float32 {
	out := make([][2]float32, len(pts))
	for i, p := range pts {
		out[i] = [2]float32{p.X - ox, p.Y - oy}
	}
	return out
}

// paintAnnots draws annotations with the painter of a view whose origin is
// (ox, oy) in display points.
func paintAnnots(p *ui.Painter, list []annot, ox, oy float32) {
	for _, a := range list {
		a.paint(p, ox, oy)
	}
}

// annots is the list of annotations of a capture, with its undos: the
// annotations and the selection they were drawn on, before each change.
type annots struct {
	sel    box
	hasSel bool
	chosen int
	list   []annot
	past   []annotState
	future []annotState
}

// annotState is one step of undo: the annotations and the selection they
// were drawn on.
type annotState struct {
	list   []annot
	sel    box
	hasSel bool
	chosen int
}

// state returns the annotations and the selection as they are now, with a
// copy of the list, so that a later change does not reach the undo.
func (a *annots) state() annotState {
	return annotState{list: append([]annot(nil), a.list...), sel: a.sel, hasSel: a.hasSel, chosen: a.chosen}
}

// restore puts back the annotations and the selection of st.
func (a *annots) restore(st annotState) {
	a.list, a.sel, a.hasSel, a.chosen = st.list, st.sel, st.hasSel, st.chosen
}

const maxUndoSteps = 80

func (a *annots) pushPast(st annotState) {
	if len(a.past) >= maxUndoSteps {
		drop := len(a.past) - maxUndoSteps + 1
		copy(a.past, a.past[drop:])
		clear(a.past[len(a.past)-drop:])
		a.past = a.past[:len(a.past)-drop]
	}
	a.past = append(a.past, st)
}

func (a *annots) clearFuture() {
	clear(a.future)
	a.future = a.future[:0]
}

// change replaces the list, keeping the change for undo.
func (a *annots) change(next []annot) {
	a.pushPast(a.state())
	a.list = next
	a.chosen = 0
	a.clearFuture()
}

// begin records the annotations as they are, before a drag that changes one
// of them in place.
func (a *annots) begin() {
	a.pushPast(a.state())
	a.clearFuture()
}

// add appends an annotation.
func (a *annots) add(x annot) { a.change(append(a.list[:len(a.list):len(a.list)], x)) }

// removeAt drops the annotation at i.
func (a *annots) removeAt(i int) {
	next := make([]annot, 0, len(a.list)-1)
	next = append(next, a.list[:i]...)
	next = append(next, a.list[i+1:]...)
	a.change(next)
}

func (a *annots) selectAt(i int) { a.chosen = i + 1 }

func (a *annots) selected() int {
	if a.chosen > 0 && a.chosen <= len(a.list) {
		return a.chosen - 1
	}
	return -1
}

func (a *annots) canUndo() bool { return len(a.past) > 0 }
func (a *annots) canRedo() bool { return len(a.future) > 0 }

func (a *annots) undo() {
	if len(a.past) == 0 {
		return
	}
	a.future = append(a.future, a.state())
	last := len(a.past) - 1
	st := a.past[last]
	a.past[last] = annotState{}
	a.past = a.past[:last]
	a.restore(st)
}

func (a *annots) redo() {
	if len(a.future) == 0 {
		return
	}
	a.pushPast(a.state())
	last := len(a.future) - 1
	st := a.future[last]
	a.future[last] = annotState{}
	a.future = a.future[:last]
	a.restore(st)
}

// nextNumber returns the number of the next badge: one past the highest one
// still on the selection, so that undoing a badge frees its number.
func (a *annots) nextNumber() int {
	next := 1
	for _, x := range a.list {
		if number := x.number(); number >= next {
			next = number + 1
		}
	}
	return next
}

// lastAt returns the topmost annotation at p.
func (a *annots) lastAt(p pt) int {
	return lastAnnotAt(a.list, p)
}

func lastAnnotAt(marks []annot, point pt) int {
	for index := len(marks) - 1; index >= 0; index-- {
		if marks[index].hit(point) {
			return index
		}
	}
	return -1
}

// pixelate returns a blocky version of the part of img inside r, to cover a
// mosaic region: the part is shrunk to a few pixels and shown again as
// large, which is what the eye reads as mosaic.
func pixelate(img *image.RGBA, r image.Rectangle, block int) *ui.Bitmap {
	return (mosaicMark{}).withPixels(pixelatePixels(img, r, block), true).bitmap
}

func pixelatePixels(img *image.RGBA, r image.Rectangle, block int) *image.RGBA {
	r = r.Intersect(img.Bounds())
	if r.Dx() <= 0 || r.Dy() <= 0 {
		return nil
	}
	block = max(block, 2)
	rw := max(r.Dx()/block, 1)
	rh := max(r.Dy()/block, 1)
	small := image.NewRGBA(image.Rect(0, 0, rw, rh))
	for y := 0; y < rh; y++ {
		sy := r.Min.Y + y*r.Dy()/rh
		for x := 0; x < rw; x++ {
			sx := r.Min.X + x*r.Dx()/rw
			copy(small.Pix[small.PixOffset(x, y):], img.Pix[img.PixOffset(sx, sy):][:4])
		}
	}
	return small
}

// abs is the absolute value of a float32.
func abs(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
