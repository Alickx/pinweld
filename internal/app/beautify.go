package app

import (
	"encoding/json"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Beautification wraps a capture in a background with a soft shadow, the
// way macOS shows a window: the picture keeps its own pixels, and a margin
// of carefully colored paper is added around it.
const (
	beautifyBackgroundTransparent = "transparent"
	beautifyBackgroundCustom      = "custom"

	beautifyMinPadding = 0
	beautifyMaxPadding = 200
	beautifyMinRadius  = 0
	beautifyMaxRadius  = 64
	beautifyMinShadow  = 0
	beautifyMaxShadow  = 100
)

// shadowLevel is how soft and dark a capture's shadow is: 0 draws none, 100
// the deepest. An earlier build wrote a plain on/off flag, so reading one
// keeps the look it chose rather than dropping the whole settings file.
type shadowLevel float64

func (s *shadowLevel) UnmarshalJSON(data []byte) error {
	var level float64
	if err := json.Unmarshal(data, &level); err == nil {
		*s = shadowLevel(level)
		return nil
	}
	var on bool
	if err := json.Unmarshal(data, &on); err == nil {
		*s = 0
		if on {
			*s = shadowLevel(defaultBeautifyPrefs().Shadow)
		}
	}
	return nil
}

// beautifyPrefs is the global look applied to screenshots that are copied
// or saved. A picture pinned to the screen is left as it was captured.
type beautifyPrefs struct {
	Enabled bool `json:"enabled"`
	// Padding and Radius are in points, so that a Retina capture gets the
	// same visual margin as one taken on a normal display; Shadow is a level
	// from 0, no shadow, to 100, the deepest.
	Padding float64     `json:"padding"`
	Radius  float64     `json:"radius"`
	Shadow  shadowLevel `json:"shadow"`
	// Background is a preset id, beautifyBackgroundTransparent, or
	// beautifyBackgroundCustom with Color.
	Background string `json:"background"`
	Color      string `json:"color,omitempty"`
}

type beautifyPreset struct {
	id, name string
	from, to ui.Color
}

// beautifyPresets are the backgrounds offered in the settings. The ids are
// written to prefs.json and must stay stable.
var beautifyPresets = [...]beautifyPreset{
	{id: "mist", name: "雾蓝", from: ui.RGB(0xEA, 0xF2, 0xFE), to: ui.RGB(0xC2, 0xD6, 0xF4)},
	{id: "aurora", name: "极光", from: ui.RGB(0xD8, 0xF4, 0xF2), to: ui.RGB(0xC4, 0xC2, 0xF2)},
	{id: "sunrise", name: "晨曦", from: ui.RGB(0xFF, 0xE7, 0xD6), to: ui.RGB(0xF6, 0xC0, 0xC3)},
	{id: "mint", name: "薄荷", from: ui.RGB(0xE1, 0xF7, 0xEB), to: ui.RGB(0xB6, 0xE4, 0xCE)},
	{id: "lilac", name: "紫霞", from: ui.RGB(0xEF, 0xE6, 0xFF), to: ui.RGB(0xD1, 0xC1, 0xF3)},
	{id: "sand", name: "暖沙", from: ui.RGB(0xFB, 0xF2, 0xE2), to: ui.RGB(0xEC, 0xD6, 0xB7)},
	{id: "ocean", name: "深海", from: ui.RGB(0xD9, 0xEA, 0xFF), to: ui.RGB(0x92, 0xB7, 0xE6)},
	{id: "slate", name: "石墨", from: ui.RGB(0x3D, 0x42, 0x4E), to: ui.RGB(0x1B, 0x1E, 0x26)},
	{id: "midnight", name: "深空", from: ui.RGB(0x27, 0x3F, 0x6B), to: ui.RGB(0x10, 0x19, 0x33)},
	{id: "paper", name: "纯白", from: ui.RGB(0xFF, 0xFF, 0xFF), to: ui.RGB(0xEF, 0xF2, 0xF7)},
}

func defaultBeautifyPrefs() beautifyPrefs {
	return beautifyPrefs{Enabled: true, Padding: 48, Radius: 12, Shadow: 45, Background: "mist"}
}

// normalizeBeautifyPrefs keeps values written by an earlier build, or by
// hand, inside what the renderer can draw.
func normalizeBeautifyPrefs(b beautifyPrefs) beautifyPrefs {
	if b.Padding < beautifyMinPadding || b.Padding > beautifyMaxPadding || math.IsNaN(b.Padding) {
		b.Padding = defaultBeautifyPrefs().Padding
	}
	if b.Radius < beautifyMinRadius || b.Radius > beautifyMaxRadius || math.IsNaN(b.Radius) {
		b.Radius = defaultBeautifyPrefs().Radius
	}
	if b.Shadow < beautifyMinShadow || b.Shadow > beautifyMaxShadow || math.IsNaN(float64(b.Shadow)) {
		b.Shadow = defaultBeautifyPrefs().Shadow
	}
	b.Color = strings.TrimSpace(b.Color)
	b.Background = strings.TrimSpace(b.Background)
	if b.Background == "" {
		b.Background = defaultBeautifyPrefs().Background
	}
	switch b.Background {
	case beautifyBackgroundTransparent:
	case beautifyBackgroundCustom:
		if _, ok := parseHexColor(b.Color); !ok {
			b.Background, b.Color = defaultBeautifyPrefs().Background, ""
		}
	default:
		if _, ok := beautifyPresetByID(b.Background); !ok {
			b.Background = defaultBeautifyPrefs().Background
		}
	}
	return b
}

func beautifyPresetByID(id string) (beautifyPreset, bool) {
	for _, preset := range beautifyPresets {
		if preset.id == id {
			return preset, true
		}
	}
	return beautifyPreset{}, false
}

// colors returns the two ends of the background gradient.
func (b beautifyPrefs) colors() (from, to ui.Color) {
	if b.Background == beautifyBackgroundTransparent {
		return ui.Transparent, ui.Transparent
	}
	if b.Background == beautifyBackgroundCustom {
		if c, ok := parseHexColor(b.Color); ok {
			return c, c
		}
	}
	if preset, ok := beautifyPresetByID(b.Background); ok {
		return preset.from, preset.to
	}
	preset, _ := beautifyPresetByID(defaultBeautifyPrefs().Background)
	return preset.from, preset.to
}

// beautifyStyle is a resolved look, in the pixels of one output: the prefs
// are in points, and a Retina capture is twice as many pixels across.
type beautifyStyle struct {
	padding, radius int
	transparent     bool
	shadow          bool
	blur, shift     int
	opacity         float64
	from, to        color.NRGBA
}

// resolve turns the prefs into pixels, or returns nil when beautification is
// off. scale is how many pixels one point of the capture is.
func (b beautifyPrefs) resolve(scale float64) *beautifyStyle {
	if !b.Enabled || scale <= 0 {
		return nil
	}
	b = normalizeBeautifyPrefs(b)
	from, to := b.colors()
	level := float64(b.Shadow) / beautifyMaxShadow
	style := &beautifyStyle{
		padding:     int(round32(float32(b.Padding), scale)),
		radius:      int(round32(float32(b.Radius), scale)),
		transparent: b.Background == beautifyBackgroundTransparent,
		from:        color.NRGBA{R: from.R, G: from.G, B: from.B, A: from.A},
		to:          color.NRGBA{R: to.R, G: to.G, B: to.B, A: to.A},
	}
	if level > 0 {
		// The level widens the shadow as it deepens it, so that a soft look
		// stays soft while it grows.
		blurPoints := 12 + 36*level
		style.shadow = true
		style.blur = max(8, int(round32(float32(blurPoints), scale)))
		style.shift = max(3, int(round32(float32(blurPoints*0.36), scale)))
		style.opacity = 0.56 * level
	}
	return style
}

// options is the canvas the style draws, in pixels.
func (b *beautifyStyle) options() canvasOptions {
	opts := canvasOptions{
		padding:     b.padding,
		radius:      b.radius,
		shadow:      b.shadow,
		shadowBlur:  b.blur,
		shadowShift: b.shift,
		shadowAlpha: b.opacity,
	}
	if !b.transparent {
		gradient := [2]color.NRGBA{b.from, b.to}
		opts.gradient = &gradient
	}
	return opts
}

// margin returns the pixels the frame adds around the picture.
func (b *beautifyStyle) margin() int { return b.options().margin() }

// apply draws the picture on the styled background.
func (b *beautifyStyle) apply(img *image.RGBA) (*image.RGBA, error) {
	if b == nil || img == nil {
		return img, nil
	}
	return buildCanvas([]*image.RGBA{img}, b.options())
}
