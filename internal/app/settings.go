package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/ax"
	"pinweld/internal/fileutil"
	"pinweld/internal/history"
	"pinweld/internal/ocr"
	"pinweld/internal/onnxocr"
)

const (
	ocrEngineSystem = "system"
	ocrEngineONNX   = "onnx"
)

// defaults are the keys and the place a screenshot goes without prefs.
const (
	defaultCaptureShortcut = "CmdOrCtrl+Shift+A"
	defaultPinShortcut     = "F3"
	defaultRepeatShortcut  = "CmdOrCtrl+Shift+D"
	defaultWindowShortcut  = "CmdOrCtrl+Alt+Shift+4"
)

// prefs are the app's settings, kept in a file of its own.
type prefs struct {
	// CaptureShortcut and PinShortcut are accelerators, as the platforms
	// write them: "CmdOrCtrl+Shift+A", "F3".
	CaptureShortcut string `json:"captureShortcut"`
	PinShortcut     string `json:"pinShortcut"`
	RepeatShortcut  string `json:"repeatShortcut"`
	WindowShortcut  string `json:"windowShortcut"`
	// SaveDir is where a screenshot goes by default, "" for the pictures
	// folder of the user.
	SaveDir string `json:"saveDir"`
	// ControlPick picks the control under the pointer inside a window,
	// through the accessibility API, rather than the whole window.
	ControlPick     bool              `json:"controlPick"`
	HistoryLimit    int               `json:"historyLimit"`
	FlatHistory     bool              `json:"flatHistory,omitempty"`
	IncludeCursor   bool              `json:"includeCursor"`
	AutoSave        bool              `json:"autoSave"`
	OutputFormat    string            `json:"outputFormat"`
	Filename        string            `json:"filenameTemplate"`
	CustomColors    [8]string         `json:"customColors"`
	Shortcuts       map[string]string `json:"shortcuts,omitempty"`
	ToolbarItems    []string          `json:"toolbarItems,omitempty"`
	OCREngine       string            `json:"ocrEngine,omitempty"`
	ModelMirror     string            `json:"modelMirror,omitempty"`
	Privacy         privacyPrefs      `json:"privacy"`
	Beautify        beautifyPrefs     `json:"beautify"`
	AutoCheckUpdate *bool             `json:"autoCheckUpdate,omitempty"`
	// RunAsAdmin starts the app with administrator rights, so that global
	// hotkeys work while a window running as administrator is in front.
	// Windows only.
	RunAsAdmin bool `json:"runAsAdmin,omitempty"`
}

func boolPtr(v bool) *bool { return &v }

func (p prefs) autoCheckUpdate() bool {
	if p.AutoCheckUpdate == nil {
		return true
	}
	return *p.AutoCheckUpdate
}

func defaultOCREngine() string {
	if !ocr.SystemSupported() {
		return ocrEngineONNX
	}
	return ocrEngineSystem
}

func defaultPrefs() prefs {
	return prefs{CaptureShortcut: defaultCaptureShortcut, PinShortcut: defaultPinShortcut, RepeatShortcut: defaultRepeatShortcut,
		WindowShortcut: defaultWindowShortcut, ControlPick: true, HistoryLimit: history.DefaultLimit, OutputFormat: "PNG", Filename: defaultFilename,
		OCREngine: defaultOCREngine(), Privacy: defaultPrivacyPrefs(), Beautify: defaultBeautifyPrefs(), AutoCheckUpdate: boolPtr(true)}
}

func ocrModelsDir() string {
	dir, err := dataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "models", "ocr")
}

func normalizeOCREngine(v string) string {
	if v == ocrEngineONNX || !ocr.SystemSupported() {
		return ocrEngineONNX
	}
	return ocrEngineSystem
}

func (a *app) syncOCREngine() {
	onnxocr.ConfigureDefault(ocrModelsDir(), a.prefs.OCREngine == ocrEngineONNX)
}

func dataDir() (string, error) {
	if !mygo.IsDev() && mygo.App.IsPackaged() {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(base, "Pinweld")
		// Rename a data directory written by an earlier name of the app, so
		// settings, history and the OCR models carry over on first launch.
		if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
			for _, earlier := range []string{"Snipaste"} {
				legacy := filepath.Join(base, earlier)
				if info, lerr := os.Stat(legacy); lerr == nil && info.IsDir() {
					_ = os.Rename(legacy, dir)
					break
				}
			}
		}
		return dir, os.MkdirAll(dir, 0o755)
	}
	if dir := os.Getenv("PINWELD_DATA_DIR"); mygo.IsDev() && dir != "" {
		return filepath.Abs(dir)
	}
	return mygo.App.Path(mygo.PathUserData)
}

// loadPrefs reads the settings, or the defaults when there are none.
func loadPrefs() prefs {
	p := defaultPrefs()
	dir, err := dataDir()
	if err != nil {
		return p
	}
	data, err := os.ReadFile(filepath.Join(dir, "prefs.json"))
	if err != nil {
		return p
	}
	if err := json.Unmarshal(data, &p); err != nil {
		log.Println("prefs:", err)
		return defaultPrefs()
	}
	// Settings written before screenshot beautification existed keep the
	// plain output they had; only a fresh install starts with it on.
	var stored struct {
		Beautify json.RawMessage `json:"beautify"`
	}
	if json.Unmarshal(data, &stored) == nil && len(stored.Beautify) == 0 {
		p.Beautify = defaultBeautifyPrefs()
		p.Beautify.Enabled = false
	} else {
		p.Beautify = normalizeBeautifyPrefs(p.Beautify)
	}
	delete(p.Shortcuts, "pin-recognize")
	// Printing left the app; old bindings of it no longer name anything.
	delete(p.Shortcuts, "print")
	delete(p.Shortcuts, "pin-print")
	if p.CaptureShortcut == "" {
		p.CaptureShortcut = defaultCaptureShortcut
	}
	if p.PinShortcut == "" {
		p.PinShortcut = defaultPinShortcut
	}
	if p.RepeatShortcut == "" {
		p.RepeatShortcut = defaultRepeatShortcut
	}
	if p.WindowShortcut == "" {
		p.WindowShortcut = defaultWindowShortcut
	}
	p.OutputFormat, _ = outputFormat(p.OutputFormat)
	if !validFilename(p.Filename) {
		p.Filename = defaultFilename
	}
	if p.HistoryLimit < 0 || p.HistoryLimit > history.MaxLimit {
		p.HistoryLimit = history.DefaultLimit
	}
	p.OCREngine = normalizeOCREngine(p.OCREngine)
	p.ToolbarItems = normalizeToolbarItems(p.ToolbarItems)
	if p.AutoCheckUpdate == nil {
		p.AutoCheckUpdate = boolPtr(true)
	}
	return p
}

// save writes the settings where loadPrefs reads them.
func (p prefs) save() error {
	dir, err := dataDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFile(filepath.Join(dir, "prefs.json"), append(data, '\n'), 0o600)
}

// settings is the window of the app's settings.
type settings struct {
	app *app
	win *mygo.Window
	// draft is what the window edits, kept apart from the prefs that work
	// until the user saves them.
	draft         prefs
	err           string
	picking       bool
	saving        bool
	historyChoice string
	page          string
	defaultDir    string
	shortcutDraft map[string]*shortcutEdit
	toolbarOrder  []toolbarID
	recording     string
	recordFocused bool
	// Offline ONNX OCR engine download/status state.
	ocrStatus        onnxocr.Status
	ocrChoice        string
	ocrBusy          bool
	ocrProgress      string
	ocrCancel        context.CancelFunc
	autoCheckUpdates bool
	updateNotice     string
	// saved says the drafts were written, until one of them changes again.
	saved bool

	// The system stores the login item; only its pending edit lives here.
	initialOpenAtLogin bool
	openAtLogin        bool
}

// openSettings shows the window of the settings, or brings it in front.
func (a *app) openSettings() {
	if a.settings != nil && a.settings.win != nil {
		a.settings.win.Show()
		a.settings.win.Focus()
		return
	}
	s := newSettings(a)
	s.initialOpenAtLogin = a.loginItemEnabled()
	s.openAtLogin = s.initialOpenAtLogin
	a.settings = s
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Pinweld 设置",
		Width:     760,
		Height:    600,
		MinWidth:  640,
		MinHeight: 430,
		Content:   ui.View(s.view),
	})
	s.win.OnClose(func(e *mygo.CloseEvent) {
		if s.saving {
			e.PreventDefault()
			return
		}
		if s.ocrCancel != nil {
			s.ocrCancel()
		}
	})
	s.win.OnClosed(func() {
		a.settings = nil
		s.win = nil
	})
	s.win.OnBlur(func() {
		s.recording = ""
		if s.win != nil {
			s.win.Invalidate()
		}
	})
}

func (a *app) openSettingsOnPage(page string) {
	a.openSettings()
	if a.settings != nil && page != "" {
		a.settings.page = page
		if a.settings.win != nil {
			a.settings.win.Invalidate()
		}
	}
}

func (s *settings) refreshOCRStatus() {
	s.ocrStatus = onnxocr.CheckStatus(ocrModelsDir())
}

func (s *settings) installONNXModels() {
	if s.ocrBusy || s.win == nil {
		return
	}
	dir := ocrModelsDir()
	if dir == "" {
		s.err = "无法确定应用数据目录，无法下载识别文件。"
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.ocrCancel = cancel
	s.ocrBusy = true
	s.err = ""
	s.ocrProgress = "准备下载离线识别文件（约 35 MB）…"
	win := s.win
	mirror := strings.TrimSpace(s.draft.ModelMirror)
	go func() {
		err := onnxocr.Install(ctx, dir, mirror, func(p onnxocr.Progress) {
			win.Update(func() {
				if s.win != win {
					return
				}
				switch p.Stage {
				case "downloading":
					if p.Size > 0 {
						pct := int(p.Downloaded * 100 / p.Size)
						s.ocrProgress = fmt.Sprintf("[%d/%d] 正在下载 %s… %d%% (%.1f / %.1f MB)",
							p.Index+1, p.Total, p.AssetName, pct, float64(p.Downloaded)/(1024*1024), float64(p.Size)/(1024*1024))
					} else {
						s.ocrProgress = fmt.Sprintf("[%d/%d] 正在下载 %s… %.1f MB",
							p.Index+1, p.Total, p.AssetName, float64(p.Downloaded)/(1024*1024))
					}
				case "verifying":
					s.ocrProgress = fmt.Sprintf("[%d/%d] 正在校验 %s…", p.Index+1, p.Total, p.AssetName)
				case "extracting":
					s.ocrProgress = fmt.Sprintf("[%d/%d] 正在解压 %s…", p.Index+1, p.Total, p.AssetName)
				case "done":
					s.ocrProgress = "离线识别文件安装完成。"
				}
			})
		})
		win.Update(func() {
			if s.win != win {
				return
			}
			s.ocrBusy = false
			s.ocrCancel = nil
			s.refreshOCRStatus()
			if err != nil {
				if errors.Is(err, context.Canceled) {
					s.ocrProgress = "已取消下载。"
				} else {
					s.ocrProgress = ""
					s.err = "离线识别文件下载失败：" + err.Error()
				}
				return
			}
			// Auto-switch to offline ONNX engine once installation succeeds.
			s.draft.OCREngine = ocrEngineONNX
			s.ocrChoice = ocrEngineChoiceLabel(ocrEngineONNX)
			s.app.prefs.OCREngine = ocrEngineONNX
			s.app.syncOCREngine()
			s.ocrProgress = fmt.Sprintf("高精度离线识别已就绪（%.1f MB），已自动启用。", float64(s.ocrStatus.InstalledBytes)/(1024*1024))
		})
	}()
}

func (s *settings) cancelONNXInstall() {
	if s.ocrCancel != nil {
		s.ocrCancel()
	}
}

func (s *settings) removeONNXModels() {
	if s.ocrBusy {
		return
	}
	if err := onnxocr.Remove(ocrModelsDir()); err != nil {
		s.err = "删除离线识别文件失败：" + err.Error()
		return
	}
	s.err = ""
	s.refreshOCRStatus()
	nextEngine := defaultOCREngine()
	s.draft.OCREngine = nextEngine
	s.ocrChoice = ocrEngineChoiceLabel(nextEngine)
	s.app.prefs.OCREngine = nextEngine
	s.app.syncOCREngine()
	if ocr.SystemSupported() {
		s.ocrProgress = "已删除离线识别文件，已切回快速识别。"
	} else {
		s.ocrProgress = "已删除离线识别文件；重新下载后即可恢复文字与表格识别。"
	}
}

// askAccessibility asks for permission to access other apps and opens the
// settings pane that lists this app.
func askAccessibility() {
	if !ax.Supported() {
		return
	}
	ax.Request()
	if err := exec.Command("open", "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility").Start(); err != nil {
		log.Println("accessibility settings:", err)
	}
}

// choose asks where screenshots go.
func (s *settings) choose() {
	if s.picking {
		return
	}
	s.picking = true
	win, dir := s.win, s.draft.SaveDir
	if dir == "" {
		dir = s.defaultDir
	}
	go func() {
		dir, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "选择保存截图的目录",
			Directory:   true,
			DefaultPath: dir,
		})
		win.Update(func() {
			if s.win != win {
				return
			}
			s.picking = false
			if err != nil {
				s.err = "目录选择失败：" + err.Error()
			} else if len(dir) > 0 {
				s.draft.SaveDir = dir[0]
			}
		})
	}()
}

// pending is the settings as the drafts would save them, checked and put in
// order as save does. page and err name the page that stops it, if any;
// the login item is not among them, as the system stores it.
func (s *settings) pending() (next prefs, page string, err error) {
	next = s.draft
	values := make(map[string]string, len(s.shortcutDraft))
	for id, value := range s.shortcutDraft {
		values[id] = value.value
	}
	if page, err = next.setShortcuts(values); err != nil {
		return next, page, err
	}
	if next.Beautify.Background == beautifyBackgroundCustom {
		if _, ok := parseHexColor(strings.TrimSpace(next.Beautify.Color)); !ok {
			return next, pageBeautify, errors.New("自定义背景色无效，请填写 #RGB 或 #RRGGBB。")
		}
	}
	next.Beautify = normalizeBeautifyPrefs(next.Beautify)
	next.Filename = strings.TrimSpace(next.Filename)
	if !validFilename(next.Filename) {
		return next, pageOutput, errors.New("文件名模板不能为空、包含目录分隔符或未知占位符，也不能超过 160 字节。")
	}
	for index, value := range next.CustomColors {
		value = strings.TrimSpace(value)
		if value != "" {
			if _, ok := parseHexColor(value); !ok || len(value) != 4 && len(value) != 7 {
				return next, pagePalette, fmt.Errorf("调色板第 %d 色无效，请填写 #RGB 或 #RRGGBB。", index+1)
			}
		}
		next.CustomColors[index] = value
	}
	next.OCREngine = normalizeOCREngine(next.OCREngine)
	next.ModelMirror = strings.TrimSpace(next.ModelMirror)
	next.ToolbarItems = encodeToolbarOrder(s.toolbarOrder, s.app.prefs.ToolbarItems)
	next.AutoCheckUpdate = boolPtr(s.autoCheckUpdates)
	if next.HistoryLimit < 0 || next.HistoryLimit > history.MaxLimit {
		return next, pageHistory, errors.New("历史保留张数必须在 0 到 500 之间。")
	}
	return next, "", nil
}

func canonicalPrefs(p prefs) prefs {
	values := make(map[string]string, len(shortcutSpecs))
	for _, spec := range shortcutSpecs {
		values[spec.id] = formatShortcutDisplay(p.shortcut(spec.id))
	}
	_, _ = p.setShortcuts(values)
	p.Beautify = normalizeBeautifyPrefs(p.Beautify)
	p.Filename = strings.TrimSpace(p.Filename)
	for index, value := range p.CustomColors {
		p.CustomColors[index] = strings.TrimSpace(value)
	}
	p.OCREngine = normalizeOCREngine(p.OCREngine)
	p.ModelMirror = strings.TrimSpace(p.ModelMirror)
	p.ToolbarItems = normalizeToolbarItems(p.ToolbarItems)
	p.AutoCheckUpdate = boolPtr(p.autoCheckUpdate())
	return p
}

// dirty reports whether the drafts differ from the settings in use, which
// includes a draft that cannot be saved, as the user must see why.
func (s *settings) dirty() bool {
	if s.openAtLogin != s.initialOpenAtLogin {
		return true
	}
	next, _, err := s.pending()
	if err != nil {
		return true
	}
	return !reflect.DeepEqual(next, canonicalPrefs(s.app.prefs))
}

func (s *settings) syncSavedDraft(saved prefs, openAtLogin bool) {
	s.draft = saved
	s.toolbarOrder = saved.toolbarOrder()
	s.historyChoice = strconv.Itoa(saved.HistoryLimit)
	s.ocrChoice = ocrEngineChoiceLabel(saved.OCREngine)
	s.autoCheckUpdates = saved.autoCheckUpdate()
	for _, spec := range shortcutSpecs {
		if edit := s.shortcutDraft[spec.id]; edit != nil {
			edit.value = formatShortcutDisplay(saved.shortcut(spec.id))
		}
	}
	s.initialOpenAtLogin = openAtLogin
	s.openAtLogin = openAtLogin
	// The window stays open: the saved drafts now match the settings in
	// use, and the save button waits for the next change.
	s.saved = true
}

// save applies the settings, and says why when a shortcut cannot be had.
func (s *settings) save() {
	if s.saving || s.win == nil || !s.dirty() {
		return
	}
	next, page, err := s.pending()
	if err != nil {
		s.page, s.err = page, err.Error()
		return
	}
	oldPrefs := s.app.prefs
	undoShortcuts, err := s.app.applyPrefs(next)
	if err != nil {
		s.page, s.err = pageAppKeys, err.Error()
		return
	}
	openAtLogin := s.openAtLogin
	changeLogin := openAtLogin != s.initialOpenAtLogin || next.RunAsAdmin != oldPrefs.RunAsAdmin
	if changeLogin {
		if err := s.app.setLoginItem(openAtLogin, next.RunAsAdmin); err != nil {
			s.page, s.err = pageGeneral, "无法更改开机自启动："+err.Error()
			s.restoreShortcuts(undoShortcuts)
			return
		}
	}
	s.err, s.recording = "", ""
	s.saving = true
	win := s.win
	go func() {
		writeErr := next.save()
		win.Update(func() {
			s.saving = false
			if writeErr != nil {
				s.err = "设置没有保存：" + writeErr.Error()
				if changeLogin {
					if restoreErr := s.app.setLoginItem(s.initialOpenAtLogin, oldPrefs.RunAsAdmin); restoreErr != nil {
						s.err += "；开机自启动恢复失败：" + restoreErr.Error()
					}
				}
				s.restoreShortcuts(undoShortcuts)
				return
			}
			s.app.prefs = next
			s.app.syncOCREngine()
			if s.app.updater != nil {
				s.app.updater.syncAutoCheck()
			}
			if s.app.applyAdminModeChange(oldPrefs, next) {
				return
			}
			s.app.setupMenu()
			if s.app.tray != nil {
				s.app.tray.SetMenu(s.app.trayMenu())
			}
			s.app.refreshShortcutViews()
			s.app.trimHistory()
			s.syncSavedDraft(next, openAtLogin)
		})
	}()
}

func (s *settings) restoreShortcuts(undo func() error) {
	if err := undo(); err != nil {
		s.err += "；快捷键恢复失败：" + err.Error()
	}
}

// applyPrefs registers the shortcuts of the settings, and keeps the ones in
// use when one cannot be had.
func (a *app) applyPrefs(next prefs) (func() error, error) {
	oldKeys, nextKeys := shortcutKeys(a.prefs), shortcutKeys(next)
	if oldKeys != nextKeys {
		for index, key := range oldKeys {
			if !mygo.GlobalShortcut.IsRegistered(key) {
				oldKeys[index] = ""
			}
		}
	}
	return switchShortcuts(oldKeys, nextKeys, a.registerShortcut, mygo.GlobalShortcut.Unregister)
}

// switchShortcuts replaces the keys together, allowing them to swap.
// Register checks availability with the operating system.
// The returned undo is used if persisting the new settings fails.
func switchShortcuts(old, next [4]string, register func(string, int) error, unregister func(string)) (func() error, error) {
	noop := func() error { return nil }
	if old == next {
		return noop, nil
	}
	restore := func() error {
		var errs []error
		for i, key := range old {
			if key != "" {
				if err := register(key, i); err != nil {
					errs = append(errs, fmt.Errorf("%s：%w", key, err))
				}
			}
		}
		return errors.Join(errs...)
	}
	for _, key := range old {
		if key != "" {
			unregister(key)
		}
	}
	for i, key := range next {
		if key == "" {
			continue
		}
		if err := register(key, i); err != nil {
			for _, added := range next[:i] {
				if added != "" {
					unregister(added)
				}
			}
			return noop, errors.Join(fmt.Errorf("%s快捷键不可用：%w", []string{"截图", "贴图", "上次区域", "活动窗口"}[i], err), restore())
		}
	}
	return func() error {
		for _, key := range next {
			if key != "" {
				unregister(key)
			}
		}
		return restore()
	}, nil
}
