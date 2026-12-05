package app

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

type shortcutScope uint8

const (
	scopeGlobal shortcutScope = 1 << iota
	scopeMenu
	scopeCapture
	scopeText
	scopePin
	scopeCrop
	scopeUtility
)

const (
	pageAppKeys     = "app-keys"
	pageCaptureKeys = "capture-keys"
	pageAnnotKeys   = "annot-keys"
	pagePinKeys     = "pin-keys"
)

type shortcutSpec struct {
	id, page, label, initial string
	scope                    shortcutScope
	extra                    ui.Modifiers
}

var globalShortcutIDs = [4]string{"capture-ui", "pin-ui", "repeat-ui", "window-ui"}

var captureNudgeKeys = [4]string{"region-left", "region-right", "region-up", "region-down"}
var pinNudgeKeys = [4]string{"pin-left", "pin-right", "pin-up", "pin-down"}
var directionKeys = [4]ui.Key{ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown}
var pinTransformKeys = [6]string{"rotate-right", "rotate-left", "mirror-x", "mirror-y", "grayscale", "invert"}

var toolKeys = [toolCount]string{
	toolSelect: "cancel", toolRect: "rect", toolEllipse: "ellipse", toolArrow: "arrow", toolPen: "pen",
	toolMarker: "marker", toolText: "text-tool", toolMosaic: "mosaic", toolNumber: "number", toolEraser: "eraser",
	toolLine: "line", toolPolyline: "polyline", toolBlur: "blur", toolLens: "lens", toolSticker: "sticker",
	toolWatermark: "watermark", toolRepair: "repair", toolRedact: "redact",
}

func isToolKey(id string) bool { return id != "" && slices.Contains(toolKeys[1:], id) }

var shortcutSpecs = allShortcutSpecs()

func allShortcutSpecs() []shortcutSpec {
	specs := []shortcutSpec{
		{"capture-ui", pageAppKeys, "截图", defaultCaptureShortcut, scopeGlobal, 0},
		{"pin-ui", pageAppKeys, "贴图", defaultPinShortcut, scopeGlobal, 0},
		{"repeat-ui", pageAppKeys, "重复上次区域", defaultRepeatShortcut, scopeGlobal, 0},
		{"window-ui", pageAppKeys, "一键截图活动窗口", defaultWindowShortcut, scopeGlobal, 0},
		{"show-history", pageAppKeys, "打开截图历史", "CmdOrCtrl+Shift+H", scopeMenu, 0},
		{"show-pin-desk", pageAppKeys, "打开贴图工作区", "CmdOrCtrl+Shift+P", scopeMenu, 0},
		{"show-settings", pageAppKeys, "打开设置", "CmdOrCtrl+,", scopeMenu, 0},
		{"dismiss-utility", pageAppKeys, "关闭长截图或内容理解窗口", "Escape", scopeUtility, 0},
		{"confirm", pageCaptureKeys, "确认当前操作", "Enter", scopeCapture, 0},
		{"cancel", pageCaptureKeys, "取消 / 返回上一步", "Escape", scopeCapture | scopeText, 0},
		{"region", pageCaptureKeys, "区域截图", "1", scopeCapture, 0},
		{"window", pageCaptureKeys, "窗口截图", "2", scopeCapture, 0},
		{"display", pageCaptureKeys, "全屏截图", "3", scopeCapture, 0},
		{"select-all", pageCaptureKeys, "选中当前屏幕", "CmdOrCtrl+A", scopeCapture, 0},
		{"last-region", pageCaptureKeys, "选择上次区域", "4", scopeCapture, 0},
		{"refresh", pageCaptureKeys, "刷新截图", "F5", scopeCapture, 0},
		{"hide-icons", pageCaptureKeys, "切换桌面图标并刷新", "F6", scopeCapture, 0},
		{"dimensions", pageCaptureKeys, "尺寸与比例", "Alt+D", scopeCapture, 0},
		{"rounded", pageCaptureKeys, "切换圆角截图", "U", scopeCapture, 0},
		{"control-parent", pageCaptureKeys, "拾取上一级控件", "Alt+Up", scopeCapture, 0},
		{"control-child", pageCaptureKeys, "拾取下一级控件", "Alt+Down", scopeCapture, 0},
		{"cursor-up", pageCaptureKeys, "光标上移一像素", "W", scopeCapture, 0},
		{"cursor-left", pageCaptureKeys, "光标左移一像素", "A", scopeCapture, 0},
		{"cursor-down", pageCaptureKeys, "光标下移一像素", "S", scopeCapture, 0},
		{"cursor-right", pageCaptureKeys, "光标右移一像素", "D", scopeCapture, 0},
		{"copy", pageCaptureKeys, "复制截图或选中标注", "CmdOrCtrl+C", scopeCapture, 0},
		{"save", pageCaptureKeys, "另存截图", "CmdOrCtrl+S", scopeCapture, 0},
		{"quick-save", pageCaptureKeys, "快速保存截图", "CmdOrCtrl+Shift+S", scopeCapture, 0},
		{"pin", pageCaptureKeys, "将选区贴图", "CmdOrCtrl+T", scopeCapture, 0},
		{"print", pageCaptureKeys, "打印截图", "CmdOrCtrl+P", scopeCapture, 0},
		{"scroll", pageCaptureKeys, "滚动长截图", "CmdOrCtrl+L", scopeCapture, 0},
		{"pick-color", pageCaptureKeys, "拾取或复制光标颜色", "C", scopeCapture, 0},
		{"older", pageCaptureKeys, "预览更早的截图", ",", scopeCapture, 0},
		{"newer", pageCaptureKeys, "预览更新的截图", ".", scopeCapture, 0},
		{"recognize", pageCaptureKeys, "快速识别文字与条码", "CmdOrCtrl+R", scopeCapture, 0},
		{"understand", pageCaptureKeys, "打开图片内容理解", "CmdOrCtrl+Alt+R", scopeCapture, 0},
		{"undo", pageAnnotKeys, "撤销标注", "CmdOrCtrl+Z", scopeCapture, 0},
		{"redo", pageAnnotKeys, "重做标注", "CmdOrCtrl+Shift+Z", scopeCapture, 0},
		{"paste-mark", pageAnnotKeys, "粘贴标注或白板图片", "CmdOrCtrl+V", scopeCapture, 0},
		{"board-fit", pageCaptureKeys, "白板适应窗口", "CmdOrCtrl+0", scopeCapture, 0},
		{"board-zoom-in", pageCaptureKeys, "白板放大", "CmdOrCtrl+=", scopeCapture, 0},
		{"board-zoom-out", pageCaptureKeys, "白板缩小", "CmdOrCtrl+-", scopeCapture, 0},
		{"delete-mark", pageAnnotKeys, "删除标注", "Delete", scopeCapture, 0},
		{"backspace-mark", pageAnnotKeys, "删除标注（备选）", "Backspace", scopeCapture, 0},
		{"confirm-text", pageAnnotKeys, "确认文字或水印", "CmdOrCtrl+Enter", scopeText, 0},
		{"privacy", pageAnnotKeys, "一键隐私打码", "CmdOrCtrl+Shift+R", scopeCapture, 0},
		{"apply-project", pagePinKeys, "完成贴图编辑", "Space", scopeCapture, 0},
		{"pin-close", pagePinKeys, "关闭贴图 / 取消裁剪", "Escape", scopePin | scopeCrop, 0},
		{"pin-edit", pagePinKeys, "再编辑贴图", "Space", scopePin, 0},
		{"pin-copy", pagePinKeys, "复制贴图", "CmdOrCtrl+C", scopePin, 0},
		{"pin-save", pagePinKeys, "保存贴图", "CmdOrCtrl+S", scopePin, 0},
		{"pin-print", pagePinKeys, "打印贴图", "CmdOrCtrl+P", scopePin, 0},
		{"pin-crop", pagePinKeys, "进入裁剪", "X", scopePin, 0},
		{"apply-crop", pagePinKeys, "应用裁剪", "Enter", scopeCrop, 0},
		{"pin-lock", pagePinKeys, "切换鼠标穿透", "L", scopePin, 0},
		{"pin-actual", pagePinKeys, "原始大小", "CmdOrCtrl+0", scopePin, 0},
		{"pin-more", pagePinKeys, "放大贴图", "CmdOrCtrl+=", scopePin, 0},
		{"pin-less", pagePinKeys, "缩小贴图", "CmdOrCtrl+-", scopePin, 0},
		{"pin-actual-alt", pagePinKeys, "原始大小（备选）", "0", scopePin, 0},
		{"pin-more-alt", pagePinKeys, "放大贴图（备选）", "=", scopePin, 0},
		{"pin-less-alt", pagePinKeys, "缩小贴图（备选）", "-", scopePin, 0},
	}
	for index, direction := range []string{"左", "右", "上", "下"} {
		name := [...]string{"Left", "Right", "Up", "Down"}[index]
		specs = append(specs,
			shortcutSpec{captureNudgeKeys[index], pageCaptureKeys, "选区向" + direction + "调整", name, scopeCapture, ui.Shift | ui.Cmd},
			shortcutSpec{pinNudgeKeys[index], pagePinKeys, "贴图向" + direction + "移动", name, scopePin, ui.Shift},
		)
	}
	for index, label := range []string{"顺时针旋转 90°", "逆时针旋转 90°", "水平镜像", "垂直镜像", "灰度", "反色"} {
		specs = append(specs, shortcutSpec{pinTransformKeys[index], pagePinKeys, label, strconv.Itoa(index + 1), scopePin, 0})
	}
	defaults := [toolCount]string{
		toolRect: "R", toolEllipse: "O", toolArrow: "Shift+A", toolPen: "P", toolMarker: "H", toolText: "T",
		toolMosaic: "M", toolNumber: "N", toolEraser: "E", toolLine: "L", toolPolyline: "K", toolBlur: "G",
		toolLens: "J", toolSticker: "B", toolWatermark: "Y", toolRepair: "I", toolRedact: "Shift+R",
	}
	for _, kind := range toolRow {
		if kind != toolSelect {
			specs = append(specs, shortcutSpec{toolKeys[kind], pageAnnotKeys, kind.label(), defaults[kind], scopeCapture, 0})
		}
	}
	return specs
}

type keyChord struct {
	mods ui.Modifiers
	key  ui.Key
	name string
}

var namedShortcutKeys = map[string]ui.Key{
	"Enter": ui.KeyEnter, "Escape": ui.KeyEscape, "Backspace": ui.KeyBackspace, "Tab": ui.KeyTab,
	"Space": ui.KeySpace, "Delete": ui.KeyDelete, "Insert": ui.KeyInsert, "Home": ui.KeyHome, "End": ui.KeyEnd,
	"PageUp": ui.KeyPageUp, "PageDown": ui.KeyPageDown, "Left": ui.KeyLeft, "Right": ui.KeyRight,
	"Up": ui.KeyUp, "Down": ui.KeyDown, "-": ui.KeyMinus, "=": ui.KeyEqual, ",": ui.KeyComma, ".": ui.KeyPeriod,
	"/": ui.KeySlash, ";": ui.KeySemicolon, "'": ui.KeyQuote, "[": ui.KeyBracketLeft, "]": ui.KeyBracketRight,
	"\\": ui.KeyBackslash, "`": ui.KeyBackquote,
}

func shortcutKeyName(key ui.Key) string {
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		return string(rune('A' + key - ui.KeyA))
	case key >= ui.Key0 && key <= ui.Key9:
		return strconv.Itoa(int(key - ui.Key0))
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		return "F" + strconv.Itoa(int(key-ui.KeyF1+1))
	}
	for name, candidate := range namedShortcutKeys {
		if key == candidate {
			return name
		}
	}
	return ""
}

func parseKeyChord(value string) (keyChord, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return keyChord{}, true
	}
	parts := strings.Split(value, "+")
	if value == "+" || strings.HasSuffix(value, "++") {
		parts = append(parts[:len(parts)-2], "Plus")
	} else if len(parts) > 1 && strings.TrimSpace(parts[len(parts)-1]) == "" {
		// Handle "⌘ + +" where spaces surround the final "+".
		if len(parts) >= 2 && strings.TrimSpace(parts[len(parts)-2]) == "" {
			parts = append(parts[:len(parts)-2], "Plus")
		}
	}
	var chord keyChord
	for _, part := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "cmdorctrl", "commandorcontrol":
			chord.mods |= ui.Cmd
		case "cmd", "command", "super", "meta", "win", "⌘":
			chord.mods |= ui.Super
		case "ctrl", "control", "⌃":
			chord.mods |= ui.Ctrl
		case "alt", "option", "altgr", "opt", "⌥":
			chord.mods |= ui.Alt
		case "shift", "⇧":
			chord.mods |= ui.Shift
		default:
			return keyChord{}, false
		}
	}
	name := strings.ToUpper(strings.TrimSpace(parts[len(parts)-1]))
	switch name {
	case "ESC":
		name = "ESCAPE"
	case "RETURN", "↩", "⏎":
		name = "ENTER"
	case "DEL", "⌦":
		name = "DELETE"
	case "⌫":
		name = "BACKSPACE"
	case "INS":
		name = "INSERT"
	case "空格", "␣":
		name = "SPACE"
	case "←":
		name = "LEFT"
	case "→":
		name = "RIGHT"
	case "↑":
		name = "UP"
	case "↓":
		name = "DOWN"
	case "PLUS":
		name = "="
		chord.mods |= ui.Shift
	}
	switch {
	case len(name) == 1 && name[0] >= 'A' && name[0] <= 'Z':
		chord.key = ui.KeyA + ui.Key(name[0]-'A')
	case len(name) == 1 && name[0] >= '0' && name[0] <= '9':
		chord.key = ui.Key0 + ui.Key(name[0]-'0')
	case strings.HasPrefix(name, "F"):
		if number, err := strconv.Atoi(name[1:]); err == nil && number > 0 && number <= 24 && name == "F"+strconv.Itoa(number) {
			if number <= 12 {
				chord.key = ui.KeyF1 + ui.Key(number-1)
			}
			chord.name = name
			return chord, true
		}
	default:
		for candidate, key := range namedShortcutKeys {
			if strings.EqualFold(candidate, name) {
				chord.key = key
				break
			}
		}
		if chord.key == ui.KeyUnknown {
			for _, native := range []string{"Num0", "Num1", "Num2", "Num3", "Num4", "Num5", "Num6", "Num7", "Num8", "Num9", "NumDec", "NumAdd", "NumSub", "NumMult", "NumDiv", "VolumeUp", "VolumeDown", "VolumeMute"} {
				if strings.EqualFold(native, name) {
					chord.name = native
					return chord, true
				}
			}
		}
	}
	chord.name = shortcutKeyName(chord.key)
	return chord, chord.name != ""
}

func (chord keyChord) formatDisplay() string {
	if chord.name == "" {
		return ""
	}
	var parts []string
	for _, modifier := range []struct {
		flag         ui.Modifiers
		name, symbol string
	}{
		{ui.Super, "Win", "⌘"}, {ui.Ctrl, "Ctrl", "⌃"}, {ui.Alt, "Alt", "⌥"}, {ui.Shift, "Shift", "⇧"},
	} {
		if chord.mods&modifier.flag == 0 {
			continue
		}
		if runtime.GOOS == "darwin" {
			parts = append(parts, modifier.symbol)
		} else {
			parts = append(parts, modifier.name)
		}
	}
	name := chord.name
	switch chord.key {
	case ui.KeyEscape:
		name = "Esc"
	case ui.KeySpace:
		name = "空格"
	case ui.KeyEnter:
		name = "↩"
	case ui.KeyLeft:
		name = "←"
	case ui.KeyRight:
		name = "→"
	case ui.KeyUp:
		name = "↑"
	case ui.KeyDown:
		name = "↓"
	}
	return strings.Join(append(parts, name), " + ")
}

func formatShortcutDisplay(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if chord, ok := parseKeyChord(raw); ok && chord.name != "" {
		return chord.formatDisplay()
	}
	return raw
}

func shortcutExample() string {
	if chord, ok := parseKeyChord(defaultCaptureShortcut); ok {
		return chord.formatDisplay()
	}
	return defaultCaptureShortcut
}

func (chord keyChord) format(symbols bool) string {
	if chord.name == "" {
		return ""
	}
	var parts []string
	for _, modifier := range []struct {
		flag         ui.Modifiers
		name, symbol string
	}{
		{ui.Super, "Cmd", "⌘"}, {ui.Ctrl, "Ctrl", "⌃"}, {ui.Alt, "Alt", "⌥"}, {ui.Shift, "Shift", "⇧"},
	} {
		if chord.mods&modifier.flag == 0 {
			continue
		}
		switch {
		case symbols && runtime.GOOS == "darwin":
			parts = append(parts, modifier.symbol)
		case symbols:
			if modifier.flag == ui.Super {
				parts = append(parts, "Win")
			} else {
				parts = append(parts, modifier.name)
			}
		case modifier.flag == ui.Cmd:
			parts = append(parts, "CmdOrCtrl")
		default:
			parts = append(parts, modifier.name)
		}
	}
	if !symbols {
		return strings.Join(append(parts, chord.name), "+")
	}
	name := chord.name
	switch chord.key {
	case ui.KeyEscape:
		name = "Esc"
	case ui.KeySpace:
		name = "空格"
	case ui.KeyEnter:
		if runtime.GOOS == "darwin" {
			name = "↩"
		} else {
			name = "Enter"
		}
	case ui.KeyLeft:
		name = "←"
	case ui.KeyRight:
		name = "→"
	case ui.KeyUp:
		name = "↑"
	case ui.KeyDown:
		name = "↓"
	}
	if runtime.GOOS == "darwin" {
		return strings.Join(append(parts, name), "")
	}
	return strings.Join(append(parts, name), "+")
}

var defaultChords = func() map[string]keyChord {
	chords := make(map[string]keyChord, len(shortcutSpecs))
	for _, spec := range shortcutSpecs {
		chords[spec.id], _ = parseKeyChord(spec.initial)
	}
	return chords
}()

func (p prefs) shortcut(id string) string {
	var legacy string
	switch id {
	case "capture-ui":
		legacy = p.CaptureShortcut
	case "pin-ui":
		legacy = p.PinShortcut
	case "repeat-ui":
		legacy = p.RepeatShortcut
	case "window-ui":
		legacy = p.WindowShortcut
	}
	if legacy == "Off" {
		return ""
	}
	if legacy != "" {
		return legacy
	}
	if value, ok := p.Shortcuts[id]; ok {
		return value
	}
	return defaultChords[id].format(false)
}

func (p prefs) chord(id string) keyChord {
	if value, ok := p.Shortcuts[id]; ok {
		chord, _ := parseKeyChord(value)
		return chord
	}
	return defaultChords[id]
}

func (p prefs) keyHint(id string) string {
	if hint := p.chord(id).format(true); hint != "" {
		return hint
	}
	return "未绑定"
}

func (a *app) keys() *prefs {
	if a != nil {
		return &a.prefs
	}
	return &prefs{}
}

func (p prefs) onShortcut(c *ui.Context, id string, action func()) {
	if chord := p.chord(id); chord.key != ui.KeyUnknown {
		c.OnShortcut(chord.mods, chord.key, action)
	}
}

// bindWindowMenuShortcuts registers the app's menu-scoped shortcuts inside a
// regular window when the platform has no global menu bar (Windows and Linux).
func (a *app) bindWindowMenuShortcuts(c *ui.Context) {
	if a == nil || runtime.GOOS == "darwin" {
		return
	}
	keys := a.keys()
	keys.onShortcut(c, "show-history", func() { a.openHistory() })
	keys.onShortcut(c, "show-pin-desk", func() { a.openPinDesk(nil) })
	keys.onShortcut(c, "show-settings", func() { a.openSettings() })
}

func (p prefs) menuShortcut(item *ui.MenuItem, id string) *ui.MenuItem {
	if chord := p.chord(id); chord.key != ui.KeyUnknown {
		return item.Shortcut(chord.mods, chord.key)
	}
	return item
}

func inputKey(event ui.InputEvent) ui.Key {
	if event.PhysicalKey != ui.KeyUnknown {
		return event.PhysicalKey
	}
	return event.Key
}

func (p prefs) shortcutAction(scope shortcutScope, event ui.InputEvent) string {
	key := inputKey(event)
	if key != ui.KeyUnknown {
		for _, spec := range shortcutSpecs {
			if spec.scope&scope == 0 {
				continue
			}
			chord := p.chord(spec.id)
			if chord.key == key && event.Mods&^spec.extra == chord.mods {
				return spec.id
			}
		}
	}
	return ""
}

func reservedWindowChord(chord keyChord) bool {
	if chord.mods == ui.Cmd && (chord.key == ui.KeyQ || chord.key == ui.KeyW || chord.key == ui.KeyM) {
		return true
	}
	return runtime.GOOS == "darwin" && (chord.key == ui.KeyH && (chord.mods == ui.Cmd || chord.mods == ui.Cmd|ui.Alt) ||
		chord.key == ui.KeyF && chord.mods == ui.Cmd|ui.Ctrl)
}

func (p *prefs) setShortcuts(values map[string]string) (string, error) {
	bindings := make(map[string]string)
	var global [4]string
	used := map[keyChord][]shortcutSpec{}
	for _, spec := range shortcutSpecs {
		value, exists := values[spec.id]
		if !exists {
			value = spec.initial
		}
		chord, ok := parseKeyChord(value)
		if !ok || chord.name != "" && chord.key == ui.KeyUnknown && spec.scope&(scopeGlobal|scopeMenu) == 0 {
			return spec.page, fmt.Errorf("%s快捷键不可用：请输入有效组合，例如 %s 或 F3", spec.label, shortcutExample())
		}
		if chord.mods&spec.extra != 0 {
			return spec.page, fmt.Errorf("%s快捷键不能包含用于加速或移动选区的修饰键", spec.label)
		}
		if chord.name != "" {
			for extra := spec.extra; ; extra = (extra - 1) & spec.extra {
				variant := chord
				variant.mods |= extra
				if spec.scope != scopeGlobal && reservedWindowChord(variant) {
					return spec.page, fmt.Errorf("%s 已用于系统窗口菜单，不能分配给「%s」", variant.format(true), spec.label)
				}
				for _, prior := range used[variant] {
					if prior.scope&spec.scope != 0 || (prior.scope|spec.scope)&(scopeGlobal|scopeMenu) != 0 {
						return spec.page, fmt.Errorf("「%s」和「%s」的快捷键冲突：%s", prior.label, spec.label, variant.format(true))
					}
				}
				used[variant] = append(used[variant], spec)
				if extra == 0 {
					break
				}
			}
		}
		if spec.scope == scopeGlobal {
			for index, id := range globalShortcutIDs {
				if id == spec.id {
					if chord.name == "" {
						global[index] = "Off"
					} else {
						global[index] = chord.format(false)
					}
				}
			}
		} else if chord != defaultChords[spec.id] {
			bindings[spec.id] = chord.format(false)
		}
	}
	p.CaptureShortcut, p.PinShortcut, p.RepeatShortcut, p.WindowShortcut = global[0], global[1], global[2], global[3]
	if len(bindings) == 0 {
		bindings = nil
	}
	p.Shortcuts = bindings
	return "", nil
}
