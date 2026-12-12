package app

import (
	"encoding/json"
	"path/filepath"
	"strings"
)

const annotStylesFile = "annot-styles.json"

// toolStyleMemory holds per-tool persisted annotation preferences.
// Zero values mean "not customized yet, use tool default".
type toolStyleMemory struct {
	Width         float32 `json:"width,omitempty"`
	FontSize      float32 `json:"fontSize,omitempty"`
	FontFamily    string  `json:"fontFamily,omitempty"`
	MosaicBlock   int     `json:"mosaicBlock,omitempty"`
	BlurStrength  int     `json:"blurStrength,omitempty"`
	WatermarkText string  `json:"watermarkText,omitempty"`
}

type annotStylesDisk struct {
	Version int                        `json:"version"`
	Tools   map[string]toolStyleMemory `json:"tools,omitempty"`
}

func toolByToolbarID(id toolbarID) (tool, bool) {
	for _, entry := range toolbarCatalog {
		if entry.action == actTool && entry.id == id {
			return entry.tool, true
		}
	}
	return toolSelect, false
}

func sanitizeToolStyleMemory(kind tool, raw toolStyleMemory) toolStyleMemory {
	var clean toolStyleMemory
	if hasStrokeWidth(kind) && raw.Width > 0 {
		spec := numWidth.spec()
		if raw.Width >= spec.min && raw.Width <= spec.max {
			clean.Width = spec.clampQuantize(raw.Width)
		}
	}
	if kind.textTool() && raw.FontSize > 0 {
		spec := numFont.spec()
		if raw.FontSize >= spec.min && raw.FontSize <= spec.max {
			clean.FontSize = spec.clampQuantize(raw.FontSize)
		}
	}
	if kind == toolMosaic && raw.MosaicBlock > 0 {
		spec := numMosaic.spec()
		if float32(raw.MosaicBlock) >= spec.min && float32(raw.MosaicBlock) <= spec.max {
			clean.MosaicBlock = int(spec.clampQuantize(float32(raw.MosaicBlock)))
		}
	}
	if kind == toolBlur && raw.BlurStrength > 0 {
		spec := numBlur.spec()
		if float32(raw.BlurStrength) >= spec.min && float32(raw.BlurStrength) <= spec.max {
			clean.BlurStrength = int(spec.clampQuantize(float32(raw.BlurStrength)))
		}
	}
	if kind.textTool() {
		if family := strings.TrimSpace(raw.FontFamily); family != "" && len(family) <= 1024 {
			clean.FontFamily = family
		}
	}
	if kind == toolWatermark && strings.TrimSpace(raw.WatermarkText) != "" {
		clean.WatermarkText = sanitizeWatermarkText(raw.WatermarkText)
	}
	return clean
}

func decodeAnnotStyles(data []byte) ([toolCount]toolStyleMemory, bool) {
	var out [toolCount]toolStyleMemory
	var disk annotStylesDisk
	if err := json.Unmarshal(data, &disk); err != nil || disk.Version != 1 {
		return out, false
	}
	for key, mem := range disk.Tools {
		kind, ok := toolByToolbarID(toolbarID(key))
		if !ok || !kind.drawable() {
			continue
		}
		out[kind] = sanitizeToolStyleMemory(kind, mem)
	}
	return out, true
}

func encodeAnnotStyles(styles [toolCount]toolStyleMemory) annotStylesDisk {
	tools := make(map[string]toolStyleMemory)
	for kind := tool(0); kind < toolCount; kind++ {
		if !kind.drawable() {
			continue
		}
		clean := sanitizeToolStyleMemory(kind, styles[kind])
		if clean == (toolStyleMemory{}) {
			continue
		}
		if id := toolbarToolID(kind); id != "" {
			tools[string(id)] = clean
		}
	}
	return annotStylesDisk{Version: 1, Tools: tools}
}

func loadAnnotStyles(path string) [toolCount]toolStyleMemory {
	var disk annotStylesDisk
	if !loadJSON(path, &disk) || disk.Version != 1 {
		return [toolCount]toolStyleMemory{}
	}
	var out [toolCount]toolStyleMemory
	for key, mem := range disk.Tools {
		kind, ok := toolByToolbarID(toolbarID(key))
		if !ok || !kind.drawable() {
			continue
		}
		out[kind] = sanitizeToolStyleMemory(kind, mem)
	}
	return out
}

func (m toolStyleMemory) widthOrDefault() float32 {
	if m.Width > 0 {
		return m.Width
	}
	return defaultStrokeWidth
}

func (m toolStyleMemory) fontOrDefault() float32 {
	if m.FontSize > 0 {
		return m.FontSize
	}
	return defaultFontSize
}

func (m toolStyleMemory) mosaicOrDefault() int {
	if m.MosaicBlock > 0 {
		return m.MosaicBlock
	}
	return defaultMosaicBlock
}

func (m toolStyleMemory) blurOrDefault() int {
	if m.BlurStrength > 0 {
		return m.BlurStrength
	}
	return defaultBlurStrength
}

// rememberToolNumeric merges a single committed numeric field into app.annotStyles
// and schedules an asynchronous disk write if anything changed.
func (a *app) rememberToolNumeric(kind tool, field numericKind, value float32) {
	if a == nil || !kind.drawable() {
		return
	}
	a.styleMu.Lock()
	mem := a.annotStyles[kind]
	updated := mem
	switch field {
	case numWidth:
		if hasStrokeWidth(kind) {
			updated.Width = numWidth.spec().clampQuantize(value)
		}
	case numFont:
		if kind.textTool() {
			updated.FontSize = numFont.spec().clampQuantize(value)
		}
	case numMosaic:
		if kind == toolMosaic {
			updated.MosaicBlock = int(numMosaic.spec().clampQuantize(value))
		}
	case numBlur:
		if kind == toolBlur {
			updated.BlurStrength = int(numBlur.spec().clampQuantize(value))
		}
	default:
		a.styleMu.Unlock()
		return
	}
	if updated == mem {
		a.styleMu.Unlock()
		return
	}
	a.annotStyles[kind] = updated
	snapshot := encodeAnnotStyles(a.annotStyles)
	path := a.annotStylesPath()
	a.styleMu.Unlock()
	if path != "" {
		a.styleWrite.save(&a.historyJobs, path, snapshot)
	}
}

// rememberWatermarkText persists the most recent non-empty watermark text in
// annot-styles.json without clearing remembered text when disabled or empty.
func (a *app) rememberWatermarkText(text string) {
	if a == nil {
		return
	}
	clean := sanitizeWatermarkText(text)
	if strings.TrimSpace(clean) == "" {
		return
	}
	a.styleMu.Lock()
	if a.annotStyles[toolWatermark].WatermarkText == clean {
		a.styleMu.Unlock()
		return
	}
	a.annotStyles[toolWatermark].WatermarkText = clean
	snapshot := encodeAnnotStyles(a.annotStyles)
	path := a.annotStylesPath()
	a.styleMu.Unlock()
	if path != "" {
		a.styleWrite.save(&a.historyJobs, path, snapshot)
	}
}

// rememberToolFontFamily persists a text tool's chosen font family in
// annot-styles.json (empty string resets to system default).
func (a *app) rememberToolFontFamily(kind tool, family string) {
	if a == nil || !kind.textTool() {
		return
	}
	clean := strings.TrimSpace(family)
	if len(clean) > 1024 {
		return
	}
	a.styleMu.Lock()
	if a.annotStyles[kind].FontFamily == clean {
		a.styleMu.Unlock()
		return
	}
	a.annotStyles[kind].FontFamily = clean
	snapshot := encodeAnnotStyles(a.annotStyles)
	path := a.annotStylesPath()
	a.styleMu.Unlock()
	if path != "" {
		a.styleWrite.save(&a.historyJobs, path, snapshot)
	}
}

func (a *app) rememberedWatermark() watermarkLayer {
	if a == nil {
		return (watermarkLayer{}).normalized()
	}
	styles := a.snapshotAnnotStyles()
	mem := styles[toolWatermark]
	color := a.annotColors[toolWatermark]
	if color.A == 0 {
		color = defaultWatermarkColor
	}
	size := mem.fontOrDefault()
	return (watermarkLayer{
		Text:   mem.WatermarkText,
		Color:  color,
		Size:   size,
		Family: mem.FontFamily,
	}).normalized()
}

func (a *app) snapshotAnnotStyles() [toolCount]toolStyleMemory {
	if a == nil {
		return [toolCount]toolStyleMemory{}
	}
	a.styleMu.Lock()
	defer a.styleMu.Unlock()
	return a.annotStyles
}

func (a *app) annotStylesPath() string {
	if a == nil || a.lastRegionPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(a.lastRegionPath), annotStylesFile)
}
