package main

import (
	"image"
	"os"
	"time"

	"github.com/egoist/mygo"
	"snipaste/internal/ax"
	"snipaste/internal/screen"
)

// trackWindow finds the window under the pointer, which a click picks: the
// smallest one, as the window in front of a region, in screen points.
func (o *overlay) trackWindow() {
	o.hasHover, o.hoverWin, o.hoverCtrl, o.ctrlLabel = false, nil, box{}, ""
	if o.hasSel || o.mode != modeIdle || o.sess == nil || o.sess.pickColor || !o.ptrKnown {
		o.control = nil
		return
	}
	sp := o.toScreen(o.ptr)
	at := image.Pt(int(round(sp.X)), int(round(sp.Y)))
	// The app in front first: a window of it is what a click means, before
	// one of another app that happens to lie there, as a see-through overlay
	// of a utility does. Then the smallest window: the one inside the other.
	own := os.Getpid()
	front := o.sess.frontPID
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
		if !o.sess.windowOnly {
			o.trackControl(at, w)
		}
	} else {
		o.control = nil
	}
}

type controlQuery struct {
	point                  image.Point
	window                 uint32
	pid                    int
	frame                  box
	bounds                 box
	label                  string
	ready                  bool
	levels                 []controlLevel
	level                  int
	hierarchy, loadingPath bool
	pendingStep            int
}

type controlLevel struct {
	bounds box
	label  string
}

func (q *controlQuery) setLevel(level int) {
	q.level = min(max(level, 0), len(q.levels)-1)
	q.bounds, q.label = q.levels[q.level].bounds, q.levels[q.level].label
}

func (o *overlay) trackControl(at image.Point, window screen.Window) {
	if query := o.control; query != nil && query.point == at && query.window == window.ID {
		o.hoverCtrl, o.ctrlLabel = query.bounds, query.label
		return
	}
	o.control = nil
	s := o.sess
	if !s.axOK || o.win == nil {
		return
	}
	if s.axHover != nil {
		s.axRetry = true
		return
	}
	if delay := 60*time.Millisecond - time.Since(s.axAt); delay > 0 {
		if !s.axRetry {
			s.axRetry = true
			time.AfterFunc(delay, func() {
				mygo.RunOnMain(s.retryControl)
			})
		}
		return
	}
	s.axRetry = false
	query := &controlQuery{point: at, window: window.ID, pid: window.PID, frame: o.hover}
	o.control, s.axHover, s.axAt = query, query, time.Now()
	s.queryControl(o, query)
}

func (s *session) retryControl() {
	if !s.axRetry || s.axHover != nil {
		return
	}
	s.axRetry = false
	if o := s.active; o != nil && o.win != nil && !s.hasSel && s.mode == modeIdle {
		o.trackWindow()
		o.win.Invalidate()
	}
}

func (s *session) pickWindow(o *overlay) {
	if !o.hasHover {
		s.sel, s.hasSel = box{}, false
		return
	}
	if s.windowOnly && o.hoverWin != nil {
		if s.app.windowStyle.isolate {
			s.captureIsolated(*o.hoverWin)
		} else {
			s.sel, s.hasSel, s.tool = o.hover, true, toolSelect
		}
		return
	}
	s.sel, s.hasSel, s.tool = s.fitPickedFrame(o.hover), true, toolSelect
	if query := o.control; query != nil {
		if query.ready {
			if !query.bounds.empty() {
				s.sel = s.fitPickedFrame(query.bounds)
				s.controlPick = query
			}
		} else {
			s.axPick = query
		}
		return
	}
	if s.axOK && o.win != nil && o.hoverWin != nil {
		sp := o.toScreen(o.ptr)
		query := &controlQuery{point: image.Pt(int(round(sp.X)), int(round(sp.Y))), window: o.hoverWin.ID, pid: o.hoverWin.PID, frame: o.hover}
		s.axPick = query
		s.queryControl(o, query)
	}
}

func (s *session) fitPickedFrame(bounds box) box {
	if s.region.ratio > 0 {
		return fitRatio(bounds, s.area(), s.region.ratio)
	}
	return bounds.clamp(s.area())
}

func (s *session) queryControl(o *overlay, query *controlQuery) {
	win, at, pid := o.win, query.point, query.pid
	go func() {
		path := ax.PathAt(pid, at.X, at.Y, false)
		win.Update(func() {
			s.finishControl(o, win, query, path)
		})
	}()
}

func (s *session) finishControl(o *overlay, win *mygo.Window, query *controlQuery, path []ax.Element) {
	if s.axHover == query {
		s.axHover = nil
		defer s.retryControl()
	}
	if o.win != win {
		return
	}
	query.ready = true
	query.levels = controlLevels(query, path)
	if len(query.levels) > 0 {
		query.setLevel(0)
	}
	if s.axPick == query {
		s.axPick = nil
		if !query.bounds.empty() && s.hasSel && s.mode == modeIdle && s.sel == s.fitPickedFrame(query.frame) {
			s.sel = s.fitPickedFrame(query.bounds)
			s.controlPick = query
			s.refresh(nil)
		}
		return
	}
	if !s.hasSel && s.mode == modeIdle && o.control == query {
		o.hoverCtrl, o.ctrlLabel = query.bounds, query.label
	}
}

func controlLevels(query *controlQuery, path []ax.Element) []controlLevel {
	var levels []controlLevel
	for _, element := range path {
		bounds := box{X: float32(element.Bounds.Min.X), Y: float32(element.Bounds.Min.Y), W: float32(element.Bounds.Dx()), H: float32(element.Bounds.Dy())}
		if !query.point.In(element.Bounds) || !query.frame.contains(bounds.center()) {
			continue
		}
		bounds = bounds.intersected(query.frame)
		if bounds.empty() || bounds == query.frame {
			continue
		}
		if len(levels) > 0 {
			leaf := levels[len(levels)-1].bounds
			if bounds == leaf || bounds.intersected(leaf) != leaf {
				continue
			}
		}
		levels = append(levels, controlLevel{bounds: bounds, label: element.Name()})
	}
	if len(levels) > 0 {
		levels = append(levels, controlLevel{bounds: query.frame, label: "窗口"})
	}
	return levels
}

func (s *session) canStepSelection(query *controlQuery) bool {
	return s.controlPick == query && s.sel == s.fitPickedFrame(query.bounds) && len(s.annots.list) == 0
}

func (s *session) stepControl(o *overlay, direction int) {
	query := o.control
	if s.hasSel {
		query = s.controlPick
		if query != nil && !s.canStepSelection(query) {
			query = nil
		}
	}
	if query == nil || !query.ready || len(query.levels) == 0 || s.windowOnly || s.region.fixed() {
		s.flash("请先用辅助功能拾取一个控件")
		return
	}
	if query.hierarchy {
		s.applyControlLevel(o, query, direction)
		return
	}
	if o.win == nil {
		return
	}
	query.pendingStep += direction
	if query.loadingPath {
		return
	}
	query.loadingPath = true
	win, at, pid := o.win, query.point, query.pid
	go func() {
		path := ax.PathAt(pid, at.X, at.Y, true)
		win.Update(func() {
			query.loadingPath = false
			steps := query.pendingStep
			query.pendingStep = 0
			if o.win != win || s.mode != modeIdle || (s.hasSel && !s.canStepSelection(query)) || (!s.hasSel && o.control != query) {
				return
			}
			levels := controlLevels(query, path)
			if len(levels) > 0 && levels[0].bounds == query.levels[0].bounds {
				query.levels = levels
			}
			query.hierarchy = true
			s.applyControlLevel(o, query, steps)
		})
	}()
}

func (s *session) applyControlLevel(o *overlay, query *controlQuery, direction int) {
	query.setLevel(query.level + direction)
	if s.hasSel {
		s.sel = s.fitPickedFrame(query.bounds)
	} else {
		o.hoverCtrl, o.ctrlLabel = query.bounds, query.label
	}
	keys := s.app.keys()
	s.flash(query.label + "  ·  " + itoa(query.level+1) + "/" + itoa(len(query.levels)) + "  ·  " + keys.keyHint("control-parent") + " 父 / " + keys.keyHint("control-child") + " 子")
	s.refresh(nil)
}
