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
	shot := project.shot()
	o := newOverlay(s, shot, image.Rect(0, 0, width, height))
	o.ready, o.win = true, p.win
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
	p.editor.text = nil
	p.editor.win = nil
	p.editor = nil
	p.app.rememberColors(s.colors)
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
	changed := s.annots.canUndo() || s.rounded != (s.project.radius > 0)
	if !changed && action == "" {
		s.close()
		return
	}
	s.blurBusy = true
	redacted := hasRedaction(job.annots)
	win := p.win
	go func() {
		img, project := job.output()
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

func (o *overlay) projectViewport() (box, float32) {
	size, canvas := o.sess.project.size, o.area().inset(24)
	canvas.H = max(canvas.H-126, 1)
	zoom := min(canvas.W/size.W, canvas.H/size.H, 2)
	w, h := size.W*zoom, size.H*zoom
	center := canvas.center()
	return box{X: center.X - w/2, Y: center.Y - h/2, W: w, H: h}, zoom
}

func (o *overlay) paintProject(painter *ui.Painter) {
	area, zoom := o.projectViewport()
	painter.Fill(o.area().rect(), ui.RGB(31, 34, 42), 0)
	painter.Fill(area.rect(), ui.RGB(58, 63, 74), 0)
	if o.sess.boardAlpha {
		paintBoardGrid(painter, area)
	}
	painter.Transform(ui.Scaling(zoom, zoom).Then(ui.Translation(area.X, area.Y)), 0, 0, func() {
		bounds := o.sess.project.size.rect()
		radius := float32(0)
		if o.sess.rounded {
			radius = 16
		}
		painter.Clip(bounds, radius, func() {
			painter.Image(o.bmp, bounds, ui.FillBox)
			o.paintEditorMarks(painter, 0, 0)
			if o.cur != nil {
				o.cur.paint(painter, 0, 0)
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
	if o.sess.blurBusy {
		o.paintPill(painter, o.area(), "正在处理图片…")
	} else if o.hint != "" && o.text == nil {
		o.paintHint(painter, o.area())
	}
}

func (o *overlay) projectSize() {
	if o.win != nil {
		bounds := o.win.ContentBounds()
		o.size = image.Pt(max(bounds.Width, 1), max(bounds.Height, 1))
	}
}
