package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"
)

const textGripHitSize = 14

type textBoxResize struct {
	owner             *overlay
	draft             *textEdit
	index, grip       int
	start             pt
	original, preview annot
}

func (s *session) textBoxForEditing() (annot, *textEdit, int) {
	if !s.hasSel || s.blurBusy || s.dimensions != nil || s.replay != nil {
		return annot{}, nil, -1
	}
	if drag := s.textResize; drag != nil {
		return drag.preview, drag.draft, drag.index
	}
	if edit := s.editingText(); edit != nil && edit.mark.text().boxed {
		return edit.mark, edit, -1
	}
	if index := s.selectedForTool(); s.mode == modeIdle && index >= 0 {
		mark := s.annots.list[index]
		if mark.tool == toolText && mark.text().boxed {
			return mark, nil, index
		}
	}
	return annot{}, nil, -1
}

func (o *overlay) buildTextGrips(c *ui.Context) {
	mark, draft, index := o.sess.textBoxForEditing()
	if draft != nil {
		mark.rot = 0 // The inline text field edits the unrotated box.
	}
	for grip, corner := range shapeGrips(mark) {
		at := o.toView(rotated(corner, mark.center(), mark.rot))
		drag := o.sess.textResize
		if !o.area().grow(textGripHitSize/2).contains(at) && (drag == nil || drag.owner != o || drag.grip != grip) {
			continue
		}
		ref := &o.textGrips[grip]
		cursor := ui.CursorResizeNWSE
		if grip%2 != 0 {
			cursor = ui.CursorResizeNESW
		}
		ui.Box(c.Key("text-grip-"+strconv.Itoa(grip))).
			Absolute().Left(at.X-textGripHitSize/2).Top(at.Y-textGripHitSize/2).Size(textGripHitSize, textGripHitSize).
			Role(ui.RoleGroup).Label("调整文字框角点").Cursor(cursor).KeepFocus().Bind(ref).
			Draw(func(p *ui.Painter, r ui.Rect) {
				r = insetRect(r, 3)
				p.Fill(r, ui.RGB(255, 255, 255), 2)
				p.Stroke(r, accent, 2, 1)
			}).HandleInput(func(ev ui.InputEvent) bool {
			r := ref.Bounds(c)
			at := o.toScreen(pt{X: r.X + ev.X, Y: r.Y + ev.Y})
			if ev.Kind == ui.InputPointerDown && ev.Button == 0 && o.sess.textResize == nil && o.sess.numDrag == nil {
				o.sess.startTextResize(o, mark, draft, index, grip, at)
				return true
			}
			return o.sess.handleTextResize(ev, at, o)
		})
	}
}

func (s *session) startTextResize(o *overlay, mark annot, draft *textEdit, index, grip int, at pt) {
	s.flushPendingNumericScroll()
	if edit := s.numEdit; edit != nil {
		edit.closeIntent = closeCommit
		edit.afterAction = nil
	}
	s.activate(o)
	if draft != nil {
		mark = draft.mark
	}
	s.textResize = &textBoxResize{owner: o, draft: draft, index: index, grip: grip, start: at, original: mark, preview: mark}
	s.refresh(o)
}

func (r *textBoxResize) resized(at pt, selection box) annot {
	mark := r.original
	if r.draft != nil {
		mark.rot = 0
	}
	corners := geometryBounds(mark).corners()
	corner := rotated(corners[r.grip], mark.center(), mark.rot)
	end := pt{X: corner.X + at.X - r.start.X, Y: corner.Y + at.Y - r.start.Y}
	if mark.rot == 0 {
		fixed := corners[(r.grip+2)%4]
		if corner.X < fixed.X {
			end.X = min(end.X, fixed.X-textBoxMinSide)
		} else {
			end.X = max(end.X, fixed.X+textBoxMinSide)
		}
		if corner.Y < fixed.Y {
			end.Y = min(end.Y, fixed.Y-textBoxMinSide)
		} else {
			end.Y = max(end.Y, fixed.Y+textBoxMinSide)
		}
	}
	end.X = min(max(end.X, selection.X), selection.maxX())
	end.Y = min(max(end.Y, selection.Y), selection.maxY())
	mark = reshape(mark, r.grip, end)
	mark.rot = r.original.rot
	return mark
}

func (s *session) handleTextResize(ev ui.InputEvent, at pt, o *overlay) bool {
	drag := s.textResize
	if drag == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		return true
	case ui.InputPointerMove:
		drag.preview = drag.resized(at, s.sel)
		s.refresh(o)
		return true
	case ui.InputPointerUp:
		s.textResize = nil
		if !ev.Canceled {
			drag.preview = drag.resized(at, s.sel)
			s.commitTextResize(drag)
		}
		if s.active != nil {
			s.active.focusTextOrCanvas()
		}
		s.refresh(nil)
		return true
	}
	return false
}

func (s *session) commitTextResize(drag *textBoxResize) {
	if geometryBounds(drag.preview) == geometryBounds(drag.original) {
		return
	}
	resize := func(mark annot) annot {
		mark.from, mark.to = drag.preview.from, drag.preview.to
		mark.data = mark.text().laidOut(geometryBounds(mark))
		return mark
	}
	if drag.draft != nil {
		if s.editingText() == drag.draft {
			drag.draft.mark = resize(drag.draft.mark)
		}
	} else if index := s.selectedForTool(); index >= 0 && index == drag.index && s.annots.list[index].tool == toolText {
		s.annots.begin()
		s.annots.list[index] = resize(s.annots.list[index])
	}
}

func (s *session) cancelTextResize() bool {
	if s.textResize == nil {
		return false
	}
	s.textResize = nil
	if s.active != nil {
		s.active.focusTextOrCanvas()
	}
	return true
}
