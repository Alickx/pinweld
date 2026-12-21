package app

import (
	"math"
	"strings"
	"sync"
	"unicode"

	"github.com/egoist/mygo/ui"
)

const (
	watermarkAngleDeg    float32 = -30
	watermarkMaxRunes            = 80
	maxWatermarkTiles            = 4000
	defaultWatermarkFont float32 = defaultFontSize
)

// defaultWatermarkColor is a neutral mid-gray at 25% opacity (alpha=64,
// matching alphaToPercent/percentToAlpha cleanly) that remains legible over
// both light and dark screenshots.
var defaultWatermarkColor = ui.Color{R: 128, G: 128, B: 128, A: percentToAlpha(25)}

// watermarkLayer holds the full-image tiled watermark configuration for a
// capture, pin project, or whiteboard.
type watermarkLayer struct {
	Text   string   `json:"text"`
	Color  ui.Color `json:"color"`
	Size   float32  `json:"size"`
	Family string   `json:"family,omitempty"`
}

func sanitizeWatermarkText(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	count := 0
	for _, r := range raw {
		if r == '\r' || r == '\n' || r == '\t' {
			r = ' '
		} else if unicode.IsControl(r) {
			continue
		}
		if count >= watermarkMaxRunes {
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

func (w *watermarkLayer) active() bool {
	return w != nil && strings.TrimSpace(w.Text) != "" && w.Color.A > 0
}

func (w watermarkLayer) normalized() watermarkLayer {
	w.Text = sanitizeWatermarkText(w.Text)
	w.Family = strings.TrimSpace(w.Family)
	if w.Color.A == 0 {
		w.Color = defaultWatermarkColor
	}
	if w.Size <= 0 {
		w.Size = defaultWatermarkFont
	}
	w.Size = numFont.spec().clampQuantize(w.Size)
	return w
}

func validWatermarkLayer(w *watermarkLayer) bool {
	if w == nil {
		return true
	}
	if len(w.Text) > 1024 || len(w.Family) > 1024 {
		return false
	}
	spec := numFont.spec()
	if w.Size < 0 || w.Size > spec.max {
		return false
	}
	return true
}

func sameWatermark(a, b *watermarkLayer) bool {
	if !a.active() && !b.active() {
		return true
	}
	if !a.active() || !b.active() {
		return false
	}
	na, nb := a.normalized(), b.normalized()
	return na == nb
}

type watermarkLayoutKey struct {
	text   string
	family string
	size   float32
}

var watermarkLayoutCache = struct {
	mu    sync.Mutex
	items map[watermarkLayoutKey]*ui.TextLayout
}{
	items: make(map[watermarkLayoutKey]*ui.TextLayout),
}

func shapedWatermarkText(text, family string, size float32) *ui.TextLayout {
	key := watermarkLayoutKey{text: text, family: family, size: size}
	watermarkLayoutCache.mu.Lock()
	if layout, ok := watermarkLayoutCache.items[key]; ok {
		watermarkLayoutCache.mu.Unlock()
		return layout
	}
	watermarkLayoutCache.mu.Unlock()

	layout := ui.ShapeText(text, ui.Font{Family: family, Size: size}, 0)

	watermarkLayoutCache.mu.Lock()
	if len(watermarkLayoutCache.items) >= 64 {
		clear(watermarkLayoutCache.items)
	}
	watermarkLayoutCache.items[key] = layout
	watermarkLayoutCache.mu.Unlock()
	return layout
}

func watermarkShadowColor(ink ui.Color) ui.Color {
	lum := (0.299*float64(ink.R) + 0.587*float64(ink.G) + 0.114*float64(ink.B)) / 255.0
	if lum > 0.55 {
		a := uint8(math.Round(float64(ink.A) * 0.28))
		return ui.Color{R: 0, G: 0, B: 0, A: a}
	}
	a := uint8(math.Round(float64(ink.A) * 0.22))
	return ui.Color{R: 255, G: 255, B: 255, A: a}
}

// paintWatermark draws a full-image diagonal staggered text watermark covering
// all of bounds, anchored at bounds.center().
func paintWatermark(p *ui.Painter, bounds box, wm watermarkLayer) {
	paintWatermarkAnchored(p, bounds, bounds.center(), wm)
}

// paintWatermarkAnchored draws a diagonal staggered text watermark covering
// bounds using anchor as the rotation and grid origin.
func paintWatermarkAnchored(p *ui.Painter, bounds box, anchor pt, wm watermarkLayer) {
	if bounds.empty() {
		return
	}
	wm = wm.normalized()
	if !wm.active() {
		return
	}
	shaped := shapedWatermarkText(wm.Text, wm.Family, wm.Size)
	tw, th := shaped.Size()
	if tw < wm.Size {
		tw = wm.Size
	}
	if th < wm.Size {
		th = wm.Size
	}
	stepX := max(tw+max(wm.Size*2.8, 56), 80)
	stepY := max(th+max(wm.Size*3.0, 64), 80)

	local := rotatedBox(bounds, anchor, -watermarkAngleDeg)
	spanW := local.W + 2*tw
	spanH := local.H + 2*th
	colsEst := spanW/stepX + 2
	rowsEst := spanH/stepY + 2
	if est := float64(colsEst) * float64(rowsEst); est > maxWatermarkTiles {
		scale := float32(math.Sqrt(est / maxWatermarkTiles))
		stepX *= scale
		stepY *= scale
	}

	rowStart := int(math.Floor(float64((local.Y - th - anchor.Y) / stepY)))
	rowEnd := int(math.Ceil(float64((local.maxY() + th - anchor.Y) / stepY)))
	shadow := watermarkShadowColor(wm.Color)

	p.Transform(ui.Rotation(watermarkAngleDeg), anchor.X, anchor.Y, func() {
		for row := rowStart; row <= rowEnd; row++ {
			var stagger float32
			if row&1 != 0 {
				stagger = stepX * 0.5
			}
			colStart := int(math.Floor(float64((local.X - tw - anchor.X - stagger) / stepX)))
			colEnd := int(math.Ceil(float64((local.maxX() + tw - anchor.X - stagger) / stepX)))
			y := anchor.Y + float32(row)*stepY - th/2
			for col := colStart; col <= colEnd; col++ {
				x := anchor.X + float32(col)*stepX + stagger - tw/2
				if shadow.A > 0 {
					p.TextLayout(shaped, x+1, y+1, shadow)
				}
				p.TextLayout(shaped, x, y, wm.Color)
			}
		}
	})
}

// activeWatermark returns a copy of the committed watermark when enabled and
// non-empty, or nil otherwise.
func (e *editor) activeWatermark() *watermarkLayer {
	if !e.watermarkOn {
		return nil
	}
	wm := e.watermark.normalized()
	if !wm.active() {
		return nil
	}
	return &wm
}

// effectiveWatermark returns the watermark to preview on screen, reflecting any
// live slider drag on toolWatermark opacity or font size without mutating the
// committed value until release.
func (e *editor) effectiveWatermark() *watermarkLayer {
	if !e.watermarkOn {
		return nil
	}
	wm := e.watermark.normalized()
	if drag := e.numDrag; drag != nil && drag.target.tool == toolWatermark && drag.target.selectedIndex < 0 {
		switch drag.target.kind {
		case numOpacity:
			wm.Color.A = percentToAlpha(int(math.Round(float64(drag.value))))
		case numFont:
			wm.Size = numFont.spec().clampQuantize(drag.value)
		}
	}
	if !wm.active() {
		return nil
	}
	return &wm
}

func (s *session) watermarkInputFocused(o *overlay) bool {
	if o != nil {
		return o.wmInputFocused
	}
	for _, ov := range s.overlays {
		if ov.wmInputFocused {
			return true
		}
	}
	return false
}

func (o *overlay) blurWatermarkInput() {
	if !o.wmInputFocused {
		return
	}
	o.wmInputFocused = false
	o.wmBlurPending = true
	o.wmInput.CancelFocus()
	o.focus.Focus()
}

func (o *overlay) setWatermarkText(raw string) {
	cleaned := sanitizeWatermarkText(raw)
	o.watermark.Text = cleaned
	if strings.TrimSpace(cleaned) != "" {
		o.watermarkOn = true
		if o.sess != nil && o.sess.app != nil {
			o.sess.app.rememberWatermarkText(cleaned)
		}
	}
}

// buildWatermarkInput mounts the inline TextInput inside the toolbar's
// secondary options row when toolWatermark is active, and reports whether
// the pointer is currently hovering it.
func (o *overlay) buildWatermarkInput(c *ui.Context) bool {
	var slot *tbItem
	for i := range o.tb.items {
		if o.tb.items[i].action == actWatermarkText {
			slot = &o.tb.items[i]
			break
		}
	}
	if slot == nil {
		if o.wmInputFocused {
			o.blurWatermarkInput()
		}
		return false
	}
	bounds := slot.b.inset(1)
	borderColor := ui.RGBA(255, 255, 255, 0.20)
	borderWidth := float32(1)
	if o.wmInputFocused {
		borderColor = accent
		borderWidth = 1.5
	}
	hovered := false
	ui.Themed(c.Key("watermark-text-slot"), toolbarFontTheme).Background(ui.Transparent).
		Absolute().Left(bounds.X).Top(bounds.Y).Size(bounds.W, bounds.H).
		IgnoreInput(o.sess.mode != modeIdle).Children(func() {
		field := ui.TextInput(c.Key("watermark-text"), &o.watermark.Text).
			Fill().MinWidth(0).MinHeight(0).
			FontSize(12).
			TextColor(ui.RGB(240, 245, 255)).
			Background(ui.RGB(22, 26, 34)).
			Border(borderWidth, borderColor).
			Radius(5).
			PaddingX(6).PaddingY(3).
			Placeholder("输入水印文字").
			MaxLength(watermarkMaxRunes).
			Label("水印文字").
			Bind(&o.wmInput).
			OnChange(func() {
				o.setWatermarkText(o.watermark.Text)
				o.sess.refresh(o)
			}).
			OnTextKey(func(key ui.TextKey) bool {
				switch key.Key {
				case ui.KeyEnter, ui.KeyEscape:
					o.setWatermarkText(key.Text())
					o.blurWatermarkInput()
					o.sess.refresh(nil)
					return true
				}
				return false
			})

		hovered = field.Hovered()
		if o.wantWatermarkFocus {
			o.wantWatermarkFocus = false
			o.wmBlurPending = false
			o.wmInput.Focus()
			o.wmInputFocused = true
			return
		}
		if field.Submitted() {
			o.setWatermarkText(o.watermark.Text)
			o.blurWatermarkInput()
			o.sess.refresh(nil)
			return
		}
		if o.wmBlurPending {
			if !field.Focused() {
				o.wmBlurPending = false
			} else {
				c.After(0)
			}
			return
		}
		o.wmInputFocused = field.Focused()
	})
	return hovered
}
