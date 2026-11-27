package main

import (
	"image"
	"math"

	"github.com/egoist/mygo/ui"
	"snipaste/internal/screen"
)

func (o *overlay) cursorPixel() image.Point {
	scale := float32(o.shot.Display.Scale)
	return image.Pt(int(math.Floor(float64((o.ptr.X+o.pos.X)*scale))), int(math.Floor(float64((o.ptr.Y+o.pos.Y)*scale))))
}

func cursorStep(at pt, key ui.Key, scale float32) (pt, bool) {
	step := 1 / scale
	switch key {
	case ui.KeyW:
		at.Y -= step
	case ui.KeyA:
		at.X -= step
	case ui.KeyS:
		at.Y += step
	case ui.KeyD:
		at.X += step
	default:
		return at, false
	}
	return at, true
}

func (s *session) nudgeCursor(o *overlay, key ui.Key, warp func(float64, float64) bool) {
	if !o.ptrKnown {
		for _, other := range s.overlays {
			if other.ptrKnown {
				o = other
				break
			}
		}
	}
	if o.shot == nil || !o.ptrKnown || o.shot.Display.Scale <= 0 {
		return
	}
	start := o.toScreen(o.ptr)
	next, moved := cursorStep(start, key, float32(o.shot.Display.Scale))
	if !moved {
		return
	}
	for _, target := range s.overlays {
		area := target.viewArea()
		if target.shot == nil || !area.contains(next) || next.X == area.maxX() || next.Y == area.maxY() {
			continue
		}
		if !warp(float64(next.X), float64(next.Y)) {
			return
		}
		s.activate(target)
		s.pointing(target)
		target.ptr, target.ptrKnown, target.mods, target.precise = target.toView(next), true, 0, true
		target.trackWindow()
		if s.mode == modeDragSel {
			s.drag.precise = true
		}
		s.updateDrag(target)
		s.refresh(nil)
		return
	}
}

func (s *session) cursorAction(o *overlay, action string) bool {
	if s.project != nil {
		return false
	}
	var key ui.Key
	switch action {
	case "cursor-up":
		key = ui.KeyW
	case "cursor-left":
		key = ui.KeyA
	case "cursor-down":
		key = ui.KeyS
	case "cursor-right":
		key = ui.KeyD
	default:
		return false
	}
	s.nudgeCursor(o, key, screen.WarpCursor)
	return true
}
