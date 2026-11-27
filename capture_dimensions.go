package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

const (
	dimensionFree  = "自由"
	dimensionSize  = "固定尺寸"
	dimensionRatio = "固定比例"
	dimensionPoint = "点 (pt)"
	dimensionPixel = "像素 (px)"
)

type regionConstraint struct {
	width, height int
	ratio         float32
	pixelScale    float64
	ratioText     string
}

func (r regionConstraint) fixed() bool { return r.width > 0 && r.height > 0 }

func (r regionConstraint) at(start, end pt, area box) (box, bool) {
	scale := max(r.pixelScale, 1)
	width, height := float32(float64(r.width)/scale), float32(float64(r.height)/scale)
	if width > area.W || height > area.H {
		return box{}, false
	}
	if end.X < start.X {
		start.X -= width
	}
	if end.Y < start.Y {
		start.Y -= height
	}
	return (box{X: start.X, Y: start.Y, W: width, H: height}).clamp(area), true
}

func fitRatio(region, area box, ratio float32) box {
	width := max(region.W, region.H*ratio)
	width = min(width, area.W, area.H*ratio)
	region.W, region.H = width, width/ratio
	return region.clamp(area)
}

func ratioDrag(start, end pt, area box, ratio float32, centered bool) box {
	availableW, availableH := area.maxX()-start.X, area.maxY()-start.Y
	if end.X < start.X {
		availableW = start.X - area.X
	}
	if end.Y < start.Y {
		availableH = start.Y - area.Y
	}
	if centered {
		availableW = min(start.X-area.X, area.maxX()-start.X)
		availableH = min(start.Y-area.Y, area.maxY()-start.Y)
	}
	width := min(max(abs(end.X-start.X), abs(end.Y-start.Y)*ratio), availableW, availableH*ratio)
	height := width / ratio
	if end.X < start.X || centered {
		start.X -= width
	}
	if end.Y < start.Y || centered {
		start.Y -= height
	}
	if centered {
		width, height = 2*width, 2*height
	}
	return box{X: start.X, Y: start.Y, W: width, H: height}
}

func (s *session) regionVisible(region box) bool {
	for _, overlay := range s.overlays {
		if region.covers(overlay.viewArea()) {
			return true
		}
	}
	return false
}

type dimensionForm struct {
	host                                  *overlay
	mode, unit, width, height, ratio, err string
}

func (s *session) openDimensions(o *overlay) {
	if s.mode != modeIdle || s.replay != nil || hasRedaction(s.annots.list) {
		return
	}
	form := &dimensionForm{host: o, mode: dimensionFree, unit: dimensionPoint, ratio: "16:9", width: "800", height: "600"}
	if s.hasSel {
		form.width, form.height = itoa(max(1, int(round(s.sel.W)))), itoa(max(1, int(round(s.sel.H))))
	}
	if s.region.fixed() {
		form.mode = dimensionSize
		form.width, form.height = itoa(s.region.width), itoa(s.region.height)
		if s.region.pixelScale > 0 {
			form.unit = dimensionPixel
		}
	} else if s.region.ratio > 0 {
		form.mode, form.ratio = dimensionRatio, s.region.ratioText
	}
	s.dimensions = form
	s.refresh(nil)
}

func (s *session) closeDimensions() {
	form := s.dimensions
	s.dimensions = nil
	if form != nil {
		form.host.focus.Focus()
	}
	s.refresh(nil)
}

func positiveSize(text string) (int, bool) {
	size, err := strconv.Atoi(strings.TrimSpace(text))
	return size, err == nil && size > 0 && size <= 16384
}

func readRatio(value string) (float32, bool) {
	left, right, found := strings.Cut(value, ":")
	width, validW := positiveSize(left)
	height, validH := positiveSize(right)
	return float32(width) / float32(max(height, 1)), found && validW && validH
}

func (s *session) applyDimensions(form *dimensionForm) {
	if s.dimensions != form {
		return
	}
	var constraint regionConstraint
	region := s.sel
	hasRegion := s.hasSel
	area := s.area()
	switch form.mode {
	case dimensionSize:
		width, validW := positiveSize(form.width)
		height, validH := positiveSize(form.height)
		if !validW || !validH {
			form.err = "宽和高必须是 1–16384 的整数。"
			return
		}
		constraint.width, constraint.height = width, height
		start := pt{X: region.X, Y: region.Y}
		anchor := s.anchor()
		if !hasRegion {
			start = form.host.viewArea().center()
			anchor = form.host
		}
		if form.unit == dimensionPixel {
			constraint.pixelScale = 1
			if anchor != nil && anchor.shot != nil && anchor.shot.Display.Scale > 0 {
				constraint.pixelScale = anchor.shot.Display.Scale
			}
		}
		if !hasRegion {
			scale := max(constraint.pixelScale, 1)
			start.X -= float32(float64(width)/scale) / 2
			start.Y -= float32(float64(height)/scale) / 2
		}
		region, hasRegion = constraint.at(start, start, area)
		if !hasRegion || !s.regionVisible(region) {
			form.err = "该尺寸放不进当前屏幕范围，请减小宽或高。"
			return
		}
	case dimensionRatio:
		ratio, valid := readRatio(form.ratio)
		if !valid {
			form.err = "请输入宽:高，例如 16:9。"
			return
		}
		constraint.ratio, constraint.ratioText = ratio, strings.TrimSpace(form.ratio)
		if hasRegion {
			region = fitRatio(region, area, ratio)
		}
	}
	s.region = constraint
	s.sel, s.hasSel = region, hasRegion
	s.axPick = nil
	s.closeDimensions()
	if constraint.pixelScale > 0 {
		s.flash(fmt.Sprintf("固定 %d × %d px · 导出倍率 %g×", constraint.width, constraint.height, constraint.pixelScale))
	}
}

func (o *overlay) buildDimensions(c *ui.Context, form *dimensionForm) {
	ui.Column(c.Key("dimensions-backdrop")).Absolute().Fill().Center().Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
		if form.host != o {
			return
		}
		o.sess.app.keys().onShortcut(c, "cancel", o.sess.closeDimensions)
		ui.Column(c.Key("dimensions")).Width(min(360, float32(o.size.X)-16)).Padding(16).Gap(10).Radius(12).
			Background(c.Theme().Surface).Children(func() {
			ui.Text(c, "选区尺寸与比例").Bold()
			ui.Row(c.Key("region-mode")).Gap(6).Children(func() {
				for _, mode := range []string{dimensionFree, dimensionSize, dimensionRatio} {
					control := ui.Button
					if mode == form.mode {
						control = ui.PrimaryButton
					}
					control(c.Key(mode), mode).OnClick(func() { form.mode, form.err = mode, "" })
				}
			})
			switch form.mode {
			case dimensionSize:
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.TextInput(c.Key("region-width"), &form.width).Placeholder("宽").Grow(1)
					ui.Text(c, "×")
					ui.TextInput(c.Key("region-height"), &form.height).Placeholder("高").Grow(1)
				})
				ui.Select(c.Key("region-unit"), &form.unit, []string{dimensionPoint, dimensionPixel})
			case dimensionRatio:
				ui.TextInput(c.Key("region-ratio"), &form.ratio).Placeholder("宽:高，例如 16:9")
			}
			if form.err != "" {
				ui.Text(c, form.err).FontSize(12).TextColor(c.Theme().Danger)
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.PrimaryButton(c.Key("region-apply"), "应用").OnClick(func() { o.sess.applyDimensions(form) })
				ui.Button(c.Key("region-cancel"), "取消").OnClick(o.sess.closeDimensions)
			})
		})
	})
}
