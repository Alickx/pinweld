package app

import (
	"image"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (s *session) projectBase() *image.RGBA {
	if s.project != nil {
		return s.project.base
	}
	return nil
}

// boardBackground returns the paper a whiteboard project draws under its
// content, nil for a capture.
func (s *session) boardBackground() *boardBackground {
	if s.project != nil {
		return s.project.Background
	}
	return nil
}

func (p *pin) beginAnnotations() {
	if p.win == nil || p.editing || p.crop != nil || p.editor != nil || p.app.capturing || p.app.sess != nil {
		return
	}
	project := p.project
	if project == nil {
		project = flatProject(p.img, p.scale())
	}
	p.savedBounds = p.win.Bounds()
	area := mygo.Screen.DisplayNearestPoint(mygo.Point{X: p.savedBounds.X, Y: p.savedBounds.Y}).WorkArea
	width, height := min(area.Width-20, 940), min(area.Height-20, 690)
	if width < 280 || height < 300 {
		return
	}
	s := &session{app: p.app, pinned: p, project: project, rounded: project.radius > 0}
	s.editor = p.app.newEditor()
	s.sel, s.hasSel, s.annots.list = project.size, true, slices.Clone(project.marks)
	if project.watermark.active() {
		s.watermarkOn = true
		s.watermark = project.watermark.normalized()
	}
	shot := project.shot()
	o := newOverlay(s, shot, image.Rect(0, 0, width, height))
	o.ready, o.win = true, p.win
	o.stopTabletInput = bindTabletInput(o)
	s.overlays, s.active = []*overlay{o}, o
	p.editor = o
	p.win.SetContentBounds(mygo.Rectangle{X: area.X + (area.Width-width)/2, Y: area.Y + (area.Height-height)/2, Width: width, Height: height})
	p.win.Invalidate()
	p.win.Focus()
}

func (p *pin) endAnnotations(s *session) {
	if p.editor == nil || p.editor.sess != s {
		return
	}
	s.clearAllNumeric()
	if stop := p.editor.stopTabletInput; stop != nil {
		stop()
	}
	p.editor.text = nil
	p.editor.win = nil
	p.editor = nil
	p.app.rememberColors(s.colors)
	p.app.rememberWatermarkText(s.watermark.Text)
	if p.win != nil {
		p.win.SetBounds(p.savedBounds)
		p.win.Invalidate()
	}
}

func (s *session) applyProject(action string) {
	p := s.pinned
	job := s.renderJob()
	if p == nil || job == nil || p.win == nil || p.editor == nil || p.editor.sess != s {
		return
	}
	changed := s.annots.canUndo() || s.rounded != (s.project.radius > 0) || !sameWatermark(s.project.watermark, s.activeWatermark())
	if !changed && action == "" {
		s.close()
		return
	}
	s.blurBusy = true
	redacted := hasRedaction(job.annots)
	win := p.win
	go func() {
		img, project := job.output(action == "复制" || action == "保存")
		bitmap := ui.NewBitmap(img)
		win.Update(func() {
			if p.win != win || p.editor == nil || p.editor.sess != s {
				return
			}
			p.img, p.source, p.bmp, p.project = img, img, bitmap, project
			p.gray, p.inverted = false, false
			if redacted {
				p.text = ""
			}
			s.close()
			p.updateAsset()
			if changed {
				p.app.rememberProject(img, project, "再编辑")
			}
			switch action {
			case "复制":
				p.copy()
			case "保存":
				p.save()
			}
		})
	}()
}

// boardView is how an infinite whiteboard is shown: zoom is the scale, and
// at is the project point drawn at the middle of the window. A zoom of 0 is
// the default of 1.
type boardView struct {
	zoom float32
	at   pt
}

const (
	boardMinZoom = 0.05
	boardMaxZoom = 8
	// Strips kept clear at the top and foot of a board for its fixed
	// toolbar and controls, so fitted content does not hide under them.
	boardToolbarStrip = 92
	boardFooterStrip  = 44
	// boardExportMargin is the paper kept around the content when a board is
	// copied, saved or pinned.
	boardExportMargin = 32
)

// boardCanvasArea is the part of the window a board's content is fitted
// into: the whole window, less strips for the fixed toolbar and controls.
func (o *overlay) boardCanvasArea() box {
	area := o.area()
	if !o.sess.whiteboard {
		area.H = max(area.H-126, 1)
		return area
	}
	inner := area.inset(24)
	inner.Y += boardToolbarStrip
	inner.H = max(inner.H-boardToolbarStrip-boardFooterStrip, 1)
	return inner
}

// boardZoom returns the scale a board is shown at.
func (s *session) boardZoom() float32 {
	if s.canvas.zoom <= 0 {
		return 1
	}
	return min(max(s.canvas.zoom, boardMinZoom), boardMaxZoom)
}

// boardOrigin returns where project (0,0) sits in the window, so that a
// project point p shows at origin + p*zoom.
func (o *overlay) boardOrigin() (pt, float32) {
	area := o.area()
	zoom := o.sess.boardZoom()
	at := o.sess.canvas.at
	return pt{X: area.center().X - at.X*zoom, Y: area.center().Y - at.Y*zoom}, zoom
}

// boardVisibleCanvas returns the part of the board the window shows, in
// project points.
func (o *overlay) boardVisibleCanvas() box {
	origin, zoom := o.boardOrigin()
	area := o.area()
	return box{X: (area.X - origin.X) / zoom, Y: (area.Y - origin.Y) / zoom, W: area.W / zoom, H: area.H / zoom}
}

// projectViewport returns the window position of project (0,0) and the
// zoom, for the transforms of a board and of a pinned picture being edited.
func (o *overlay) projectViewport() (box, float32) {
	if o.sess.whiteboard {
		origin, zoom := o.boardOrigin()
		return box{X: origin.X, Y: origin.Y}, zoom
	}
	size, canvas := o.sess.project.size, o.boardCanvasArea()
	zoom := float32(1)
	if area := o.boardCanvasArea(); area.W > 0 && area.H > 0 && size.W > 0 && size.H > 0 {
		zoom = min(area.W/size.W, area.H/size.H, 2)
	}
	if z := o.sess.canvas.zoom; z > 0 {
		zoom = min(max(z, boardMinZoom), boardMaxZoom)
	}
	w, h := size.W*zoom, size.H*zoom
	center := canvas.center()
	return box{X: center.X - w/2, Y: center.Y - h/2, W: w, H: h}, zoom
}

// zoomBoardAt scales the board by factor, keeping the project point under
// at in the window where it is.
func (s *session) zoomBoardAt(o *overlay, at pt, factor float32) {
	if s.project == nil || o == nil || factor <= 0 {
		return
	}
	origin, zoom := o.boardOrigin()
	point := pt{X: (at.X - origin.X) / zoom, Y: (at.Y - origin.Y) / zoom}
	next := min(max(zoom*factor, boardMinZoom), boardMaxZoom)
	area := o.area()
	s.canvas.zoom = next
	s.canvas.at = pt{X: point.X - (at.X-area.center().X)/next, Y: point.Y - (at.Y-area.center().Y)/next}
}

// panBoardBy scrolls the board by dx, dy window points.
func (s *session) panBoardBy(o *overlay, dx, dy float32) {
	if s.project == nil || o == nil {
		return
	}
	zoom := s.boardZoom()
	s.canvas.zoom = zoom
	s.canvas.at.X += dx / zoom
	s.canvas.at.Y += dy / zoom
}

// fitBoard shows all of a board's content, or its origin when it is empty.
func (s *session) fitBoard() {
	if s.active != nil {
		s.fitBoardIn(s.active)
		return
	}
	s.canvas = boardView{zoom: 1}
}

func (s *session) fitBoardIn(o *overlay) {
	area := o.boardCanvasArea()
	bounds := s.boardContentBounds()
	if bounds.empty() || area.W <= 0 || area.H <= 0 {
		s.canvas = boardView{zoom: 1}
		return
	}
	zoom := min(area.W/bounds.W, area.H/bounds.H) * 0.92
	zoom = min(max(zoom, boardMinZoom), 1)
	s.canvas = boardView{zoom: zoom, at: bounds.center()}
}

// boardContentBounds returns the box the board's content covers, in project
// points, or an empty box when there is nothing on it.
func (s *session) boardContentBounds() box {
	var out box
	for _, mark := range s.annots.list {
		out = out.union(mark.bounds())
	}
	return out
}

// boardAwayFromContent reports whether the window has drifted off the
// board's content, so that a control to bring it back is worth showing.
func (o *overlay) boardAwayFromContent() bool {
	bounds := o.sess.boardContentBounds()
	if bounds.empty() {
		return false
	}
	return !o.boardVisibleCanvas().contains(bounds.center())
}

// revealContent brings the piece of content nearest the window back into
// view, so that a board panned far away is one click from its work.
func (s *session) revealContent(o *overlay) {
	if s.boardContentBounds().empty() {
		return
	}
	var best box
	bestDist := float32(-1)
	for _, mark := range s.annots.list {
		if d := dist(mark.center(), s.canvas.at); bestDist < 0 || d < bestDist {
			best, bestDist = mark.bounds(), d
		}
	}
	if s.canvas.zoom <= 0 {
		s.canvas.zoom = 1
	}
	s.canvas.at = best.center()
	s.flash("已回到内容")
}

// boardViewCenter is the middle of the window, where the zoom keys keep the
// board still.
func (o *overlay) boardViewCenter() pt { return o.area().center() }

// boardKey handles the keys that look at and stack a whiteboard: zoom,
// fitting, nudging and layer order.
func (s *session) boardKey(o *overlay, ev ui.InputEvent, action string) bool {
	if s.project == nil || !s.whiteboard || s.mode != modeIdle {
		return false
	}
	switch action {
	case "board-fit":
		s.fitBoard()
		s.flash("白板已适应内容")
		s.refresh(nil)
		return true
	case "board-zoom-in":
		s.zoomBoardAt(o, o.boardViewCenter(), 1.25)
		s.refresh(nil)
		return true
	case "board-zoom-out":
		s.zoomBoardAt(o, o.boardViewCenter(), 0.8)
		s.refresh(nil)
		return true
	}
	// Command-plus is Shift-equal on most keyboards, which the shortcut
	// matcher leaves to Shift; a board still zooms on it.
	if ev.Mods&ui.Cmd != 0 {
		switch ev.Key {
		case ui.KeyEqual:
			s.zoomBoardAt(o, o.boardViewCenter(), 1.25)
			s.refresh(nil)
			return true
		case ui.KeyMinus:
			s.zoomBoardAt(o, o.boardViewCenter(), 0.8)
			s.refresh(nil)
			return true
		}
	}
	if ev.Key == ui.KeyBracketLeft || ev.Key == ui.KeyBracketRight {
		index := s.annots.selected()
		if index < 0 {
			return false
		}
		dir := -1
		if ev.Key == ui.KeyBracketRight {
			dir = 1
		}
		if ev.Mods&ui.Shift != 0 {
			dir *= 2
		}
		s.arrangeBoardMark(index, dir)
		return true
	}
	index := s.annots.selected()
	if index < 0 {
		return false
	}
	step := float32(1)
	if ev.Mods&ui.Shift != 0 {
		step = 10
	}
	var dx, dy float32
	switch ev.Key {
	case ui.KeyLeft:
		dx = -step
	case ui.KeyRight:
		dx = step
	case ui.KeyUp:
		dy = -step
	case ui.KeyDown:
		dy = step
	default:
		return false
	}
	if !ev.Repeat {
		s.annots.begin()
	}
	s.annots.list[index] = s.annots.list[index].moved(dx, dy)
	s.refresh(nil)
	return true
}

func (o *overlay) paintProject(painter *ui.Painter) {
	if o.sess.whiteboard {
		o.paintBoard(painter)
		return
	}
	o.paintFiniteProject(painter)
}

// paintBoard draws an infinite whiteboard: its paper over the whole window,
// the pattern and the marks, then the selection and the foot controls.
func (o *overlay) paintBoard(p *ui.Painter) {
	area := o.area()
	bg := boardBackground{Pattern: boardPlain, Theme: boardWhite}
	if o.sess.project.Background != nil {
		bg = *o.sess.project.Background
	}
	if c, ok := bg.fillColor(); ok {
		p.Fill(area.rect(), c, 0)
	} else {
		paintBoardChecker(p, area)
	}
	origin, zoom := o.boardOrigin()
	visible := o.boardVisibleCanvas()
	p.Transform(ui.Scaling(zoom, zoom).Then(ui.Translation(origin.X, origin.Y)), 0, 0, func() {
		switch bg.Pattern {
		case boardGrid:
			paintBoardLines(p, visible, bg.inkColor())
		case boardDots:
			paintBoardDots(p, visible, bg.inkColor())
		}
		o.paintEditorMarks(p, 0, 0)
		if o.cur != nil {
			o.cur.paint(p, 0, 0)
		}
		if wm := o.effectiveWatermark(); wm != nil {
			anchor := pt{}
			if content := o.sess.boardContentBounds(); !content.empty() {
				anchor = content.center()
			}
			paintWatermarkAnchored(p, visible, anchor, *wm)
		}
	})
	if index := o.annots.selected(); index >= 0 && o.tool == toolSelect && o.mode != modeText {
		mark := o.annots.list[index]
		if mark.tool != toolText || !mark.text().boxed {
			p.Stroke(o.toViewBox(mark.bounds()).rect(), accent, 0, 1)
			o.paintEditGrips(p)
		}
		if mark.tool != toolRedact {
			o.paintRotationGrip(p)
		}
	}
	o.paintBoardStatus(p, area, zoom)
	o.paintBoardPills(p, area)
}

// paintBoardPills draws the moment's hint and the picture prompt over a
// board, and what its slow work is doing.
func (o *overlay) paintBoardPills(p *ui.Painter, area box) {
	switch {
	case o.sess.blurBusy:
		o.paintPill(p, area, "正在处理图片…")
	case o.sess.importing:
		o.paintPill(p, area, "正在导入图片…")
	case o.sess.copying:
		o.paintPill(p, area, "正在复制白板…")
	case o.sess.saving:
		o.paintPill(p, area, "正在保存白板…")
	case o.sess.pinning:
		o.paintPill(p, area, "正在生成贴图…")
	case o.hintActive() && o.text == nil:
		o.paintHint(p, area)
	case o.text == nil:
		if index := o.annots.selected(); index >= 0 && o.annots.list[index].tool == toolImage && o.mode == modeIdle {
			o.paintPill(p, area, "拖动移动 · 角点或边线缩放（Shift 等比、锁定比例） · 旋转把手转动 · [ ] 调整层级 · Delete 删除")
		}
	}
}

// paintFiniteProject draws a pinned picture being edited: its pixels in its
// box, with the marks and the selection on them.
func (o *overlay) paintFiniteProject(painter *ui.Painter) {
	area, zoom := o.projectViewport()
	painter.Fill(o.area().rect(), ui.RGB(31, 34, 42), 0)
	painter.Fill(area.rect(), ui.RGB(58, 63, 74), 0)
	painter.Transform(ui.Scaling(zoom, zoom).Then(ui.Translation(area.X, area.Y)), 0, 0, func() {
		bounds := o.sess.project.size.rect()
		radius := float32(0)
		if o.sess.rounded {
			radius = 16
		}
		painter.Clip(bounds, radius, func() {
			if bg := o.sess.project.Background; bg != nil {
				paintBoardBackground(painter, o.sess.project.size, o.sess.project.size, *bg, false)
			}
			painter.Image(o.bmp, bounds, ui.FillBox)
			o.paintEditorMarks(painter, 0, 0)
			if o.cur != nil {
				o.cur.paint(painter, 0, 0)
			}
			if wm := o.effectiveWatermark(); wm != nil {
				paintWatermark(painter, o.sess.project.size, *wm)
			}
		})
	})
	if index := o.annots.selected(); index >= 0 && o.tool == toolSelect && o.mode != modeText {
		mark := o.annots.list[index]
		if mark.tool != toolText || !mark.text().boxed {
			painter.Stroke(o.toViewBox(mark.bounds()).rect(), accent, 0, 1)
			o.paintEditGrips(painter)
		}
		if mark.tool != toolRedact {
			o.paintRotationGrip(painter)
		}
	}
	switch {
	case o.sess.blurBusy:
		o.paintPill(painter, o.area(), "正在处理图片…")
	case o.hintActive() && o.text == nil:
		o.paintHint(painter, o.area())
	}
}

// paintBoardStatus shows the zoom and how many pictures the board holds, so
// that a demo always knows how much of the board it is looking at.
func (o *overlay) paintBoardStatus(p *ui.Painter, area box, zoom float32) {
	if !o.sess.whiteboard {
		return
	}
	label := itoa(int(round(zoom*100))) + "%"
	if count, _ := o.sess.boardImageStats(); count > 0 {
		label += " · " + itoa(count) + " 张图片"
	}
	tw, th := p.MeasureText(0, ui.Span{Text: label, Size: 11.5, Weight: 500})
	bw, bh := tw+18, th+10
	b := box{X: area.W - bw - 12, Y: area.H - bh - 12, W: bw, H: bh}
	p.Fill(b.rect(), ui.RGBA(20, 20, 22, 0.78), bh/2)
	p.Stroke(b.rect(), ui.RGBA(255, 255, 255, 0.12), bh/2, 1)
	p.Text(b.X+9, b.Y+5, label, 11.5, ui.RGBA(255, 255, 255, 0.9))
}

func (o *overlay) projectSize() {
	if o.win != nil {
		bounds := o.win.ContentBounds()
		o.size = image.Pt(max(bounds.Width, 1), max(bounds.Height, 1))
	}
}
