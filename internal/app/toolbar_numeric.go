package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	defaultStrokeWidth  float32 = 2
	defaultFontSize     float32 = 20
	defaultMosaicBlock  int     = 14
	defaultBlurStrength int     = 6
)

// numericKind identifies one of the five continuous numeric controls shown in
// the capture toolbar options row.
type numericKind uint8

const (
	numNone numericKind = iota
	numOpacity
	numWidth
	numFont
	numMosaic
	numBlur
)

// numericSpec describes the range, step, snap presets, and display formatting
// of a numeric toolbar control.
type numericSpec struct {
	kind     numericKind
	action   tbAction
	tool     tool // toolMosaic or toolBlur for actMosaic, otherwise toolSelect
	name     string
	unit     string
	min      float32
	max      float32
	step     float32
	presets  []float32
	decimals int
}

var numericSpecs = [...]numericSpec{
	numOpacity: {
		kind:    numOpacity,
		action:  actOpacity,
		name:    "不透明度",
		unit:    "%",
		min:     1,
		max:     100,
		step:    1,
		presets: []float32{25, 50, 75, 100},
	},
	numWidth: {
		kind:     numWidth,
		action:   actWidth,
		name:     "线宽",
		unit:     "pt",
		min:      0.5,
		max:      32,
		step:     0.5,
		presets:  strokeWidths[:],
		decimals: 1,
	},
	numFont: {
		kind:    numFont,
		action:  actFont,
		name:    "字号",
		unit:    "pt",
		min:     6,
		max:     200,
		step:    1,
		presets: fontSizes[:],
	},
	numMosaic: {
		kind:    numMosaic,
		action:  actMosaic,
		tool:    toolMosaic,
		name:    "马赛克粒度",
		unit:    "px",
		min:     2,
		max:     64,
		step:    1,
		presets: []float32{8, 14, 24},
	},
	numBlur: {
		kind:    numBlur,
		action:  actMosaic,
		tool:    toolBlur,
		name:    "模糊强度",
		unit:    "σ",
		min:     1,
		max:     16,
		step:    1,
		presets: []float32{3, 6, 10},
	},
}

func (k numericKind) spec() numericSpec {
	if int(k) < len(numericSpecs) {
		return numericSpecs[k]
	}
	return numericSpec{}
}

func numericKindForAction(action tbAction, kind tool) numericKind {
	switch action {
	case actOpacity:
		return numOpacity
	case actWidth:
		return numWidth
	case actFont:
		return numFont
	case actMosaic:
		if kind == toolBlur {
			return numBlur
		}
		return numMosaic
	}
	return numNone
}

func (it tbItem) numericKind() numericKind {
	if it.numeric != numNone {
		return it.numeric
	}
	return numericKindForAction(it.action, it.tool)
}

func (it tbItem) isNumeric() bool {
	return it.numericKind() != numNone
}

// hasColorOptions reports whether kind shows the color palette and opacity slider.
func hasColorOptions(kind tool) bool {
	switch kind {
	case toolRect, toolEllipse, toolArrow, toolLine, toolPolyline, toolPen, toolMarker,
		toolText, toolWatermark, toolNumber, toolLens, toolSticker:
		return true
	}
	return false
}

// hasStrokeWidth reports whether kind uses stroke width (or badge/lens border width).
func hasStrokeWidth(kind tool) bool {
	switch kind {
	case toolRect, toolEllipse, toolArrow, toolLine, toolPolyline, toolPen, toolMarker,
		toolNumber, toolLens:
		return true
	}
	return false
}

// alphaToPercent converts an 8-bit alpha byte to a display percentage (0..100).
// Every integer percent in 1..100 round-trips stably through percentToAlpha.
func alphaToPercent(a uint8) int {
	return (int(a)*100 + 127) / 255
}

// percentToAlpha converts a 1..100 percentage to an 8-bit alpha byte (3..255).
func percentToAlpha(pct int) uint8 {
	pct = min(max(pct, 1), 100)
	return uint8((pct*255 + 50) / 100)
}

// clampQuantize clamps value to [s.min, s.max] and rounds to the nearest step.
func (s numericSpec) clampQuantize(v float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return s.min
	}
	v = min(max(v, s.min), s.max)
	steps := math.Round(float64(v-s.min) / float64(s.step))
	q := float64(s.min) + steps*float64(s.step)
	if q < float64(s.min) {
		q = float64(s.min)
	}
	if q > float64(s.max) {
		q = float64(s.max)
	}
	return float32(q)
}

// stepDelta moves value by delta steps, clamping to [s.min, s.max].
func (s numericSpec) stepDelta(v float32, delta int) float32 {
	base := s.clampQuantize(v)
	next := float64(base) + float64(delta)*float64(s.step)
	return s.clampQuantize(float32(next))
}

// formatNumber formats v without its unit (for inline text input).
func (s numericSpec) formatNumber(v float32) string {
	if s.decimals == 0 {
		return strconv.Itoa(int(math.Round(float64(v))))
	}
	rounded := math.Round(float64(v)*10) / 10
	if math.Abs(rounded-math.Round(rounded)) < 0.001 {
		return strconv.Itoa(int(math.Round(rounded)))
	}
	return strconv.FormatFloat(rounded, 'f', 1, 32)
}

// formatValue formats v with its unit (for toolbar readout and tooltip).
func (s numericSpec) formatValue(v float32) string {
	return s.formatNumber(v) + s.unit
}

// parseInput parses user-entered text into a clamped & quantized numeric value.
func (s numericSpec) parseInput(raw string) (float32, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	// Strip a trailing unit if the user kept or typed it.
	if s.unit != "" && strings.HasSuffix(trimmed, s.unit) {
		trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, s.unit))
	}
	if trimmed == "" {
		return 0, false
	}
	val, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	return s.clampQuantize(float32(val)), true
}

func (s numericSpec) rangeHint() string {
	return fmt.Sprintf("%s范围 %s–%s%s", s.name, s.formatNumber(s.min), s.formatNumber(s.max), s.unit)
}

// norm returns the normalized 0..1 track fraction for value (clamped to endpoints).
func (s numericSpec) norm(v float32) float32 {
	if s.max <= s.min {
		return 0
	}
	t := (v - s.min) / (s.max - s.min)
	return min(max(t, 0), 1)
}

const (
	numItemDefaultW float32 = 130
	numItemMinW     float32 = 90
	numReadoutW     float32 = 46
	numInnerGap     float32 = 4
	numTrackPadX    float32 = 7
	numThumbRadius  float32 = 5
	numTrackHeight  float32 = 3
	numSnapRadius   float32 = 2.5
)

// numericRects derives consistent sub-rectangles from a numeric tbItem's bounds.
type numericRects struct {
	trackHit  box // full-height interactive track area
	readout   box // clickable readout area (and inline TextInput anchor)
	trackLeft float32
	trackSpan float32
	trackY    float32
}

func numericItemRects(b box) numericRects {
	readoutW := min(numReadoutW, max(b.W*0.42, 34))
	trackW := max(b.W-readoutW-numInnerGap, 24)
	trackHit := box{X: b.X, Y: b.Y, W: trackW, H: b.H}
	readout := box{X: b.X + trackW + numInnerGap, Y: b.Y + 2, W: max(b.W-trackW-numInnerGap, 20), H: max(b.H-4, 16)}
	left := trackHit.X + numTrackPadX
	right := trackHit.maxX() - numTrackPadX
	if right < left+4 {
		left = trackHit.X + 2
		right = trackHit.maxX() - 2
	}
	return numericRects{
		trackHit:  trackHit,
		readout:   readout,
		trackLeft: left,
		trackSpan: max(right-left, 1),
		trackY:    b.Y + b.H/2,
	}
}

func (r numericRects) thumbX(spec numericSpec, v float32) float32 {
	return r.trackLeft + spec.norm(v)*r.trackSpan
}

// valueAtX maps pointer X along the slider track to a quantized value, optionally
// snapping lightly to preset ticks when snap is true.
func (s numericSpec) valueAtX(r numericRects, x float32, snap bool) float32 {
	if r.trackSpan <= 0 {
		return s.min
	}
	t := (x - r.trackLeft) / r.trackSpan
	if t <= 0 {
		return s.min
	}
	if t >= 1 {
		return s.max
	}
	if snap && len(s.presets) > 0 {
		bestDist := float32(math.MaxFloat32)
		var bestPreset float32
		found := false
		for i, preset := range s.presets {
			px := r.thumbX(s, preset)
			// Bound snap radius to at most half the distance to neighbors/endpoints so
			// endpoints and intermediate values remain reachable.
			maxReach := numSnapRadius
			if d := px - r.trackLeft; d > 0 {
				maxReach = min(maxReach, d*0.45)
			}
			if d := (r.trackLeft + r.trackSpan) - px; d > 0 {
				maxReach = min(maxReach, d*0.45)
			}
			if i > 0 {
				prevX := r.thumbX(s, s.presets[i-1])
				maxReach = min(maxReach, abs(px-prevX)*0.45)
			}
			if i+1 < len(s.presets) {
				nextX := r.thumbX(s, s.presets[i+1])
				maxReach = min(maxReach, abs(nextX-px)*0.45)
			}
			dist := abs(x - px)
			if dist <= maxReach && dist < bestDist {
				bestDist = dist
				bestPreset = preset
				found = true
			}
		}
		if found {
			return s.clampQuantize(bestPreset)
		}
	}
	raw := s.min + t*(s.max-s.min)
	return s.clampQuantize(raw)
}

// valueFromStyle reads the current numeric value for kind from style.
func (s numericSpec) valueFromStyle(style markStyle) float32 {
	switch s.kind {
	case numOpacity:
		return float32(alphaToPercent(style.color.A))
	case numWidth:
		return style.width
	case numFont:
		return style.font
	case numMosaic, numBlur:
		return float32(style.block)
	}
	return s.min
}

// applyToStyle writes value into the corresponding field of style.
func (s numericSpec) applyToStyle(style markStyle, v float32) markStyle {
	v = s.clampQuantize(v)
	switch s.kind {
	case numOpacity:
		style.color.A = percentToAlpha(int(math.Round(float64(v))))
	case numWidth:
		style.width = v
	case numFont:
		style.font = v
	case numMosaic, numBlur:
		style.block = int(math.Round(float64(v)))
	}
	return style
}

// numericTarget identifies the draft, committed mark, or tool defaults a
// numeric gesture applies to.
type numericTarget struct {
	kind          numericKind
	tool          tool
	selectedIndex int // -1 if no committed mark is the target
	draft         *textEdit
}

func (t numericTarget) isEffectOnAnnot() bool {
	return t.selectedIndex >= 0 && (t.kind == numMosaic || t.kind == numBlur)
}

func (s *session) targetForNumeric(kind numericKind, toolID tool, selected int) numericTarget {
	return numericTarget{kind: kind, tool: toolID, selectedIndex: selected, draft: s.editingText()}
}

func (s *session) numericStyle(kind numericKind) (markStyle, numericTarget) {
	style, selected := s.currentStyle()
	return style, s.targetForNumeric(kind, style.tool, selected)
}

// numericDrag holds an active slider pointer-drag transaction.
type numericDrag struct {
	owner      *overlay
	target     numericTarget
	baseStyle  markStyle
	startValue float32
	value      float32
	changed    bool
	rects      numericRects
}

// numericScroll holds hover-wheel state (touchpad remainder + effect debounce).
type numericScroll struct {
	owner        *overlay
	target       numericTarget
	baseStyle    markStyle
	startValue   float32
	value        float32
	remainder    float32
	lastAt       time.Time
	pendingApply bool
	applyAt      time.Time
}

// numericEdit holds an active inline TextInput editing a slider's readout.
type numericEdit struct {
	owner      *overlay
	target     numericTarget
	baseStyle  markStyle
	startValue float32
	draft      string
	handle     ui.Handle
	focused    bool
	// closeIntent is set when an outside pointer press wants to finish the
	// edit on the next view pass (after TextInput syncs any queued typing).
	closeIntent numericCloseIntent
	afterAction *tbItem
}

type numericCloseIntent uint8

const (
	closeNone numericCloseIntent = iota
	closeCommit
	closeCancel
)

// pendingNumericEffect tracks an in-flight asynchronous Gaussian blur rebake
// triggered by committing a numeric control edit.
type pendingNumericEffect struct {
	token       uint64
	target      numericTarget
	mark        annot
	afterAction *tbItem
}

const (
	scrollPreciseUnit     float32 = 12
	scrollMaxStepsPerTick int     = 3
	scrollIdleReset               = 200 * time.Millisecond
	scrollEffectDebounce          = 200 * time.Millisecond
)

// numericDisplayValue returns the value to render on the toolbar slider for kind,
// preferring an active drag or pending scroll preview on the same target.
func (s *session) numericDisplayValue(kind numericKind, style markStyle, selected int) float32 {
	return s.numericValue(s.targetForNumeric(kind, style.tool, selected), style)
}

func (s *session) numericValue(target numericTarget, style markStyle) float32 {
	if s.numDrag != nil && s.numDrag.target == target {
		return s.numDrag.value
	}
	if s.numScroll != nil && s.numScroll.pendingApply && s.numScroll.target == target {
		return s.numScroll.value
	}
	return target.kind.spec().valueFromStyle(style)
}

// previewTextMark supplies the live typography for the inline text field.
func (s *session) previewTextMark(edit *textEdit) annot {
	drag := s.numDrag
	if drag == nil || !drag.changed || drag.target.draft != edit || !s.targetStillValid(drag.target, drag.baseStyle) {
		return edit.mark
	}
	next := drag.target.kind.spec().applyToStyle(drag.baseStyle, drag.value)
	return applyStyleToMark(edit.mark, next)
}

// previewAnnot returns the annotation at index with any live numeric drag
// preview applied (without mutating annots.list).
func (e *editor) previewAnnot(index int) annot {
	mark := e.annots.list[index]
	drag := e.numDrag
	if drag == nil || !drag.changed || drag.target.selectedIndex != index || drag.target.isEffectOnAnnot() {
		return mark
	}
	if mark.tool != drag.target.tool {
		return mark
	}
	next := drag.target.kind.spec().applyToStyle(drag.baseStyle, drag.value)
	return applyStyleToMark(mark, next)
}

func (e *editor) previewAnnots() []annot {
	drag := e.numDrag
	if drag == nil || !drag.changed || drag.target.selectedIndex < 0 || drag.target.selectedIndex >= len(e.annots.list) || drag.target.isEffectOnAnnot() {
		return e.annots.list
	}
	out := make([]annot, len(e.annots.list))
	copy(out, e.annots.list)
	out[drag.target.selectedIndex] = e.previewAnnot(drag.target.selectedIndex)
	return out
}

func (s *session) cancelNumericDrag() bool {
	if s.numDrag == nil {
		return false
	}
	s.numDrag = nil
	return true
}

func (s *session) clearNumericScroll() {
	s.numScroll = nil
}

func (s *session) cancelNumericEdit(restoreFocus bool) bool {
	edit := s.numEdit
	if edit == nil {
		return false
	}
	s.numEdit = nil
	if restoreFocus && edit.owner != nil {
		edit.owner.focusTextOrCanvas()
	}
	return true
}

func (s *session) cancelPendingNumericEffect() bool {
	if s.numEffect == nil {
		return false
	}
	s.numEffectSeq++
	s.numEffect = nil
	s.blurBusy = false
	return true
}

func (s *session) flushPendingNumericScroll() {
	sc := s.numScroll
	if sc == nil || !sc.pendingApply {
		return
	}
	s.numScroll = nil
	if sc.value == sc.startValue {
		return
	}
	s.commitNumeric(sc.target, sc.baseStyle, sc.startValue, sc.value, nil)
}

func (s *session) clearAllNumeric() {
	s.numDrag = nil
	s.numScroll = nil
	s.numEdit = nil
	s.cancelPendingNumericEffect()
}

// targetStillValid verifies that target still refers to the same selection/tool state.
func (s *session) targetStillValid(target numericTarget, base markStyle) bool {
	cur, currentTarget := s.numericStyle(target.kind)
	return target == currentTarget && cur == base
}

func (s *session) startNumericDrag(o *overlay, it tbItem, ptr pt, mods ui.Modifiers) {
	s.flushPendingNumericScroll()
	kind := it.numericKind()
	spec := kind.spec()
	style, target := s.numericStyle(kind)
	startVal := spec.valueFromStyle(style)
	rects := numericItemRects(it.b)
	val := spec.valueAtX(rects, ptr.X, mods&ui.Shift == 0)
	s.numDrag = &numericDrag{
		owner:      o,
		target:     target,
		baseStyle:  style,
		startValue: startVal,
		value:      val,
		changed:    val != startVal,
		rects:      rects,
	}
	if s.numDrag.changed && s.numDrag.target.isEffectOnAnnot() {
		s.flash("松手应用" + spec.name)
	}
	s.refresh(o)
}

func (s *session) updateNumericDrag(o *overlay, x float32, mods ui.Modifiers) {
	drag := s.numDrag
	if drag == nil {
		return
	}
	if !s.targetStillValid(drag.target, drag.baseStyle) {
		s.numDrag = nil
		s.refresh(o)
		return
	}
	spec := drag.target.kind.spec()
	val := spec.valueAtX(drag.rects, x, mods&ui.Shift == 0)
	if val == drag.value {
		return
	}
	drag.value = val
	drag.changed = val != drag.startValue
	if drag.changed && drag.target.isEffectOnAnnot() {
		s.flash("松手应用" + spec.name)
	}
	s.refresh(o)
}

func (s *session) finishNumericDrag(o *overlay, x float32, mods ui.Modifiers, canceled bool) {
	drag := s.numDrag
	if drag == nil {
		return
	}
	s.numDrag = nil
	if canceled || !s.targetStillValid(drag.target, drag.baseStyle) {
		s.refresh(o)
		return
	}
	spec := drag.target.kind.spec()
	val := spec.valueAtX(drag.rects, x, mods&ui.Shift == 0)
	if val != drag.startValue {
		s.commitNumeric(drag.target, drag.baseStyle, drag.startValue, val, nil)
	}
	s.refresh(o)
}

// handleNumericScroll applies hover wheel/trackpad scrolling over a numeric toolbar item.
func (s *session) handleNumericScroll(o *overlay, it tbItem, ev ui.InputEvent) bool {
	if s.numDrag != nil || s.numEdit != nil || ev.Momentum {
		return false
	}
	if abs(ev.DX) > abs(ev.DY) || ev.DY == 0 {
		return false
	}
	kind := it.numericKind()
	spec := kind.spec()
	style, target := s.numericStyle(kind)

	now := ev.Time
	if now.IsZero() {
		now = time.Now()
	}

	sc := s.numScroll
	if sc != nil && (sc.target != target || sc.owner != o || (!sc.pendingApply && now.Sub(sc.lastAt) > scrollIdleReset)) {
		if sc.pendingApply {
			s.flushPendingNumericScroll()
			style, target = s.numericStyle(kind)
		}
		sc = nil
		s.numScroll = nil
	}

	// Positive scroll up (negative DY in MyGo screen coords where positive DY scrolls down)
	// increases the numeric value.
	dir := -ev.DY
	var steps int
	if !ev.Precise {
		if dir > 0 {
			steps = 1
		} else if dir < 0 {
			steps = -1
		}
		if sc != nil {
			sc.remainder = 0
		}
	} else {
		if sc == nil {
			curVal := spec.valueFromStyle(style)
			sc = &numericScroll{
				owner:      o,
				target:     target,
				baseStyle:  style,
				startValue: curVal,
				value:      curVal,
			}
			s.numScroll = sc
		}
		if (sc.remainder > 0 && dir < 0) || (sc.remainder < 0 && dir > 0) {
			sc.remainder = 0
		}
		acc := sc.remainder + dir
		rawSteps := int(acc / scrollPreciseUnit)
		sc.remainder = acc - float32(rawSteps)*scrollPreciseUnit
		if rawSteps > scrollMaxStepsPerTick {
			rawSteps = scrollMaxStepsPerTick
			sc.remainder = 0
		} else if rawSteps < -scrollMaxStepsPerTick {
			rawSteps = -scrollMaxStepsPerTick
			sc.remainder = 0
		}
		steps = rawSteps
	}

	if sc != nil {
		sc.lastAt = now
	}
	if steps == 0 {
		return true
	}

	baseVal := spec.valueFromStyle(style)
	if sc != nil && sc.pendingApply {
		baseVal = sc.value
	}
	nextVal := spec.stepDelta(baseVal, steps)
	if nextVal == baseVal {
		if sc != nil {
			sc.remainder = 0
		}
		return true
	}

	if target.isEffectOnAnnot() {
		if sc == nil {
			curVal := spec.valueFromStyle(style)
			sc = &numericScroll{
				owner:      o,
				target:     target,
				baseStyle:  style,
				startValue: curVal,
				value:      curVal,
			}
			s.numScroll = sc
		}
		sc.value = nextVal
		sc.pendingApply = true
		sc.applyAt = now.Add(scrollEffectDebounce)
		sc.lastAt = now
		s.refresh(o)
		return true
	}

	s.commitNumeric(target, style, baseVal, nextVal, nil)
	if sc != nil {
		sc.baseStyle, _ = s.currentStyle()
		sc.startValue = nextVal
		sc.value = nextVal
	}
	s.refresh(o)
	return true
}

func (s *session) openNumericEdit(o *overlay, it tbItem) {
	s.flushPendingNumericScroll()
	s.cancelNumericDrag()
	kind := it.numericKind()
	spec := kind.spec()
	style, target := s.numericStyle(kind)
	startVal := spec.valueFromStyle(style)
	edit := &numericEdit{
		owner:      o,
		target:     target,
		baseStyle:  style,
		startValue: startVal,
		draft:      spec.formatNumber(startVal),
	}
	edit.handle.SelectAll()
	s.numEdit = edit
	s.refresh(o)
}

// finishNumericEdit commits or cancels the active inline numeric edit.
// explicitEnter indicates the user pressed Enter (invalid input stays open with a hint).
func (s *session) finishNumericEdit(raw string, commit, explicitEnter bool) bool {
	return s.finishNumericEditWithFocus(raw, commit, explicitEnter, true)
}

func (s *session) finishNumericEditWithFocus(raw string, commit, explicitEnter, restoreFocus bool) bool {
	edit := s.numEdit
	if edit == nil {
		return false
	}
	spec := edit.target.kind.spec()
	var value float32
	if commit {
		value, commit = spec.parseInput(raw)
		if !commit && explicitEnter {
			s.flash("请输入有效数字，" + spec.rangeHint())
			s.refresh(edit.owner)
			return false
		}
	}

	s.numEdit = nil
	if restoreFocus && edit.owner != nil {
		edit.owner.focusTextOrCanvas()
	}
	after := edit.afterAction
	if commit && value != edit.startValue && s.targetStillValid(edit.target, edit.baseStyle) {
		if s.commitNumeric(edit.target, edit.baseStyle, edit.startValue, value, after) {
			s.refresh(edit.owner)
			return true
		}
	}
	if after != nil && edit.owner != nil {
		edit.owner.act(*after)
		return true
	}
	s.refresh(edit.owner)
	return true
}

// buildNumericEdit mounts the inline TextInput sibling covering the readout box.
func (o *overlay) buildNumericEdit(c *ui.Context) {
	edit := o.sess.numEdit
	if edit == nil || edit.owner != o {
		return
	}
	if !o.sess.targetStillValid(edit.target, edit.baseStyle) {
		o.sess.cancelNumericEdit(!edit.focused || edit.handle.Focused(c))
		return
	}
	var targetItem *tbItem
	for i := range o.tb.items {
		it := &o.tb.items[i]
		if it.numericKind() == edit.target.kind {
			targetItem = it
			break
		}
	}
	if targetItem == nil {
		o.sess.cancelNumericEdit(!edit.focused || edit.handle.Focused(c))
		return
	}
	rects := numericItemRects(targetItem.b)
	spec := edit.target.kind.spec()
	kb := ui.KeyboardNumber
	if spec.decimals > 0 {
		kb = ui.KeyboardDecimal
	}
	keyName := fmt.Sprintf("num-edit-%d-%d-%d", edit.target.kind, edit.target.tool, edit.target.selectedIndex)
	field := ui.TextInput(c.Key(keyName), &edit.draft).
		Absolute().Left(rects.readout.X).Top(rects.readout.Y).Size(rects.readout.W, rects.readout.H).
		FontSize(12).
		TextColor(ui.RGB(240, 245, 255)).
		Background(ui.RGB(22, 26, 34)).
		Border(1.5, accent).
		Radius(5).
		PaddingX(4).PaddingY(2).
		TextAlign(ui.End).
		MaxLength(8).
		Keyboard(kb).
		InputMethod(false).
		Label(spec.name + "数值").
		Bind(&edit.handle).
		OnTextKey(func(key ui.TextKey) bool {
			if o.sess.numEdit != edit {
				return false
			}
			switch key.Key {
			case ui.KeyEnter:
				o.sess.finishNumericEdit(key.Text(), true, true)
				return true
			case ui.KeyEscape:
				o.sess.finishNumericEdit("", false, false)
				return true
			case ui.KeyTab:
				o.sess.finishNumericEdit(key.Text(), true, false)
				return true
			}
			return false
		})

	if edit.closeIntent != closeNone {
		intent := edit.closeIntent
		edit.closeIntent = closeNone
		o.sess.finishNumericEdit(edit.draft, intent == closeCommit, false)
		c.After(0)
		return
	}
	if field.Submitted() {
		o.sess.finishNumericEdit(edit.draft, true, true)
		c.After(0)
		return
	}
	if field.Focused() {
		edit.focused = true
	} else if field.FocusLeft() && edit.focused {
		// The pointer can have moved focus to another control, including a
		// font chooser that needs to keep it while its options are open.
		o.sess.finishNumericEditWithFocus(edit.draft, true, false, false)
		c.After(0)
	}
}

// paintNumericItem draws an inline slider track, preset ticks, thumb, and clickable readout.
func (o *overlay) paintNumericItem(p *ui.Painter, it tbItem, itemIndex int) {
	kind := it.numericKind()
	spec := kind.spec()
	rects := numericItemRects(it.b)
	style, target := o.sess.numericStyle(kind)
	val := o.sess.numericValue(target, style)

	editingThis := o.sess.numEdit != nil && o.sess.numEdit.owner == o &&
		o.sess.numEdit.target == target
	draggingThis := o.sess.numDrag != nil && o.sess.numDrag.target == target

	hotItem := itemIndex == o.tb.hover && it.enabled
	hotTrack := draggingThis || (hotItem && o.ptrKnown && rects.trackHit.contains(o.ptr))
	hotReadout := !editingThis && hotItem && o.ptrKnown && rects.readout.contains(o.ptr)

	// Track background.
	trackY := rects.trackY - numTrackHeight/2
	p.Fill(ui.Rect{X: rects.trackLeft, Y: trackY, W: rects.trackSpan, H: numTrackHeight},
		ui.RGBA(255, 255, 255, 0.20), numTrackHeight/2)

	// Preset tick dots along the track.
	for _, preset := range spec.presets {
		px := rects.thumbX(spec, preset)
		p.Fill(ui.Rect{X: px - 1, Y: rects.trackY - 1, W: 2, H: 2}, ui.RGBA(255, 255, 255, 0.45), 1)
	}

	// Active fill segment.
	thumbX := rects.thumbX(spec, val)
	fillW := max(thumbX-rects.trackLeft, 0)
	fillColor := ui.RGB(74, 154, 255)
	if draggingThis {
		fillColor = ui.RGB(108, 176, 255)
	}
	if fillW > 0 {
		p.Fill(ui.Rect{X: rects.trackLeft, Y: trackY, W: fillW, H: numTrackHeight}, fillColor, numTrackHeight/2)
	}

	// Thumb circle.
	radius := numThumbRadius
	if draggingThis {
		radius = 6
	} else if hotTrack {
		radius = 5.5
	}
	thumbRect := ui.Rect{X: thumbX - radius, Y: rects.trackY - radius, W: 2 * radius, H: 2 * radius}
	p.Fill(thumbRect, ui.RGB(240, 245, 255), radius)
	p.Stroke(thumbRect, ui.RGBA(10, 132, 255, 0.9), radius, 1.2)

	// Readout capsule (hidden while inline TextInput overlays it).
	if !editingThis {
		rr := rects.readout.rect()
		bg := ui.RGBA(255, 255, 255, 0.06)
		ink := ui.RGB(225, 232, 243)
		if hotReadout {
			bg = ui.RGBA(255, 255, 255, 0.14)
			ink = ui.RGB(255, 255, 255)
		} else if draggingThis {
			bg = ui.RGB(51, 70, 96)
			ink = ui.RGB(168, 207, 255)
		}
		p.Fill(rr, bg, 5)
		label := spec.formatValue(val)
		tw, th := p.MeasureText(0, ui.Span{Text: label, Size: 11.5})
		p.Text(rr.X+(rr.W-tw)/2, rr.Y+(rr.H-th)/2, label, 11.5, ink)
	}
}
