package main

import (
	"image"
	"os"
	"time"

	"snipaste/internal/ax"
	"snipaste/internal/screen"
)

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
