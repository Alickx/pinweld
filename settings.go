package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"snipaste/internal/ax"
	"snipaste/internal/fileutil"
	"snipaste/internal/history"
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
	ControlPick   bool      `json:"controlPick"`
	HistoryLimit  int       `json:"historyLimit"`
	FlatHistory   bool      `json:"flatHistory,omitempty"`
	IncludeCursor bool      `json:"includeCursor"`
	AutoSave      bool      `json:"autoSave"`
	OutputFormat  string    `json:"outputFormat"`
	Filename      string    `json:"filenameTemplate"`
	CustomColors  [8]string `json:"customColors"`
}

func defaultPrefs() prefs {
	return prefs{CaptureShortcut: defaultCaptureShortcut, PinShortcut: defaultPinShortcut, RepeatShortcut: defaultRepeatShortcut,
		WindowShortcut: defaultWindowShortcut, ControlPick: true, HistoryLimit: history.DefaultLimit, OutputFormat: "PNG", Filename: defaultFilename}
}

func dataDir() (string, error) {
	if !mygo.IsDev() && mygo.App.IsPackaged() {
		// Keep the production data in place after changing the bundle name
		// so it can be distinguished from the original app in System Settings.
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(base, "Snipaste")
		return dir, os.MkdirAll(dir, 0o755)
	}
	if dir := os.Getenv("SNIPASTE_DATA_DIR"); mygo.IsDev() && dir != "" {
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
}

// openSettings shows the window of the settings, or brings it in front.
func (a *app) openSettings() {
	if a.settings != nil && a.settings.win != nil {
		a.settings.win.Show()
		a.settings.win.Focus()
		return
	}
	s := &settings{app: a, draft: a.prefs, historyChoice: strconv.Itoa(a.prefs.HistoryLimit)}
	a.settings = s
	s.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Snipaste 设置",
		Width:     540,
		Height:    680,
		MinWidth:  460,
		MinHeight: 440,
		Content:   ui.View(s.view),
	})
	s.win.OnClose(func(e *mygo.CloseEvent) {
		if s.saving {
			e.PreventDefault()
		}
	})
	s.win.OnClosed(func() {
		a.settings = nil
		s.win = nil
	})
}

// view builds the settings window.
func (s *settings) view(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Padding(20).Gap(14).Children(func() {
		ui.Scroll(c.Key("settings-scroll")).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(14).Children(func() {
				ui.Text(c, "快捷键").Bold()
				ui.Column(c).Gap(8).Children(func() {
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "截图").Width(72)
						ui.TextInput(c.Key("capture-ui"), &s.draft.CaptureShortcut).
							Placeholder(defaultCaptureShortcut).Grow(1).Disabled(s.saving)
					})
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "粘贴为贴图").Width(72)
						ui.TextInput(c.Key("pin-ui"), &s.draft.PinShortcut).
							Placeholder(defaultPinShortcut).Grow(1).Disabled(s.saving)
					})
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "上次区域").Width(72)
						ui.TextInput(c.Key("repeat-ui"), &s.draft.RepeatShortcut).
							Placeholder(defaultRepeatShortcut).Grow(1).Disabled(s.saving)
					})
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "活动窗口").Width(72)
						ui.TextInput(c.Key("window-ui"), &s.draft.WindowShortcut).
							Placeholder(defaultWindowShortcut).Grow(1).Disabled(s.saving)
					})
					ui.Text(c, "写法同系统菜单：⌘⇧A 写作 CmdOrCtrl+Shift+A，功能键直接写 F3。").
						FontSize(12).TextColor(t.TextMuted)
				})

				ui.Text(c, "拾取").Bold()
				ui.Column(c).Gap(8).Children(func() {
					ui.Checkbox(c.Key("include-cursor"), &s.draft.IncludeCursor, "截图包含鼠标指针").Disabled(s.saving)
					ui.Checkbox(c.Key("controls"), &s.draft.ControlPick, "识别窗口里的控件（需要辅助功能权限）").Disabled(s.saving)
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						if ax.Authorized() {
							ui.Text(c, "已授权：悬停或单击拾取控件，用 ⌥↑ / ⌥↓ 切换层级。").
								FontSize(12).TextColor(t.TextMuted)
							return
						}
						ui.Text(c, "未授权：现在只能选中整个窗口。").
							FontSize(12).TextColor(t.TextMuted).Grow(1)
						if ui.Button(c, "去授权…").Clicked() {
							s.askAccessibility()
						}
					})
				})

				ui.Text(c, "保存目录").Bold()
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					dir := s.draft.SaveDir
					if dir == "" {
						dir = s.app.saveDir()
					}
					ui.Text(c, dir).FontSize(12).TextColor(t.TextMuted).Grow(1).SingleLine()
					if ui.Button(c, "选择…").Disabled(s.saving || s.picking).Clicked() {
						s.choose()
					}
					if ui.Button(c, "默认").Disabled(s.saving).Clicked() {
						s.draft.SaveDir = ""
					}
				})
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Select(c.Key("output-format"), &s.draft.OutputFormat, outputFormats).Label("默认导出格式").Width(100).Disabled(s.saving)
					ui.Checkbox(c.Key("auto-save"), &s.draft.AutoSave, "复制或贴图后自动保存").Disabled(s.saving)
				})
				ui.TextInput(c.Key("filename-template"), &s.draft.Filename).Placeholder(defaultFilename).Disabled(s.saving)
				ui.Text(c, "文件名模板（不含扩展名）：{kind} {date} {time} {width} {height}。快捷保存：⌘⇧S。").FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, "截图历史").Bold()
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "保留张数").Width(72)
					if s.historyChoice == "" {
						s.historyChoice = strconv.Itoa(s.draft.HistoryLimit)
					}
					ui.Select(c.Key("history-retention"), &s.historyChoice, []string{"0", "20", "100", "500"}).Grow(1).Disabled(s.saving).
						OnChange(func() { s.draft.HistoryLimit, _ = strconv.Atoi(s.historyChoice) })
				})
				ui.Text(c, "0 暂停新记录；已有图片可在历史窗口清空。容量上限 256 MiB。").
					FontSize(12).TextColor(t.TextMuted)
				ui.Checkbox(c.Key("flat-history"), &s.draft.FlatHistory, "仅保留合成图（不保留可编辑原图）").Disabled(s.saving)
				ui.Text(c, "可编辑工程含模糊与遮挡下的原图。此选项不清理已有记录。").FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, "标注调色板").Bold()
				ui.Text(c, "可替换下列色块，输入十六进制颜色（如 #FF6600）；留空保留默认色。").FontSize(12).TextColor(t.TextMuted)
				for offset := 0; offset < len(palette); offset += 4 {
					ui.Row(c.Key(fmt.Sprintf("palette-row-%d", offset))).Gap(6).Children(func() {
						for index := offset; index < offset+4; index++ {
							swatch := palette[index]
							ui.TextInput(c.Key(fmt.Sprintf("palette-%d", index)), &s.draft.CustomColors[index]).
								Placeholder(fmt.Sprintf("#%02X%02X%02X", swatch.R, swatch.G, swatch.B)).MinWidth(0).Grow(1).Disabled(s.saving)
						}
					})
				}
			})
		})

		if s.err != "" {
			ui.Text(c, s.err).FontSize(12).TextColor(t.Danger)
		}

		ui.Row(c).AlignItems(ui.End).Gap(10).Children(func() {
			if ui.Button(c, "恢复默认").Disabled(s.saving).Clicked() {
				s.draft = defaultPrefs()
				s.historyChoice = strconv.Itoa(s.draft.HistoryLimit)
				s.err = ""
			}
			if ui.PrimaryButton(c.Key("settings-save"), "保存").Disabled(s.saving || s.picking).Clicked() {
				s.save()
			}
			if ui.Button(c, "关闭").Disabled(s.saving).Clicked() {
				if s.win != nil {
					s.win.Close()
				}
			}
		})
	})
}

// askAccessibility asks the system for the accessibility permission, which
// control picking reads, and opens the pane of the settings that lists the
// app: macOS counts a grant from the next start of the app.
func (s *settings) askAccessibility() {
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
		dir = s.app.saveDir()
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

// save applies the settings, and says why when a shortcut cannot be had.
func (s *settings) save() {
	if s.saving || s.win == nil {
		return
	}
	next := s.draft
	next.CaptureShortcut = strings.TrimSpace(next.CaptureShortcut)
	next.PinShortcut = strings.TrimSpace(next.PinShortcut)
	next.RepeatShortcut = strings.TrimSpace(next.RepeatShortcut)
	next.WindowShortcut = strings.TrimSpace(next.WindowShortcut)
	next.Filename = strings.TrimSpace(next.Filename)
	if next.CaptureShortcut == "" || next.PinShortcut == "" || next.RepeatShortcut == "" || next.WindowShortcut == "" {
		s.err = "四个快捷键都要填。"
		return
	}
	if !validFilename(next.Filename) {
		s.err = "文件名模板不能为空、包含目录分隔符或未知占位符，也不能超过 160 字节。"
		return
	}
	for index, value := range next.CustomColors {
		value = strings.TrimSpace(value)
		if value != "" {
			if _, ok := parseHexColor(value); !ok || len(value) != 4 && len(value) != 7 {
				s.err = fmt.Sprintf("调色板第 %d 色无效，请填写 #RGB 或 #RRGGBB。", index+1)
				return
			}
		}
		next.CustomColors[index] = value
	}
	if next.HistoryLimit < 0 || next.HistoryLimit > history.MaxLimit {
		s.err = "历史保留张数必须在 0 到 500 之间。"
		return
	}
	undo, err := s.app.applyPrefs(next)
	if err != nil {
		s.err = err.Error()
		return
	}
	s.err = ""
	s.saving = true
	win := s.win
	go func() {
		err := next.save()
		win.Update(func() {
			s.saving = false
			if err != nil {
				s.err = "设置没有保存：" + err.Error()
				if restoreErr := undo(); restoreErr != nil {
					s.err += "；快捷键恢复失败：" + restoreErr.Error()
				}
				return
			}
			s.app.prefs = next
			s.app.setupMenu()
			if s.app.tray != nil {
				s.app.tray.SetMenu(s.app.trayMenu())
			}
			s.app.trimHistory()
			if s.win == win {
				win.Close()
			}
		})
	}()
}

// applyPrefs registers the shortcuts of the settings, and keeps the ones in
// use when one cannot be had.
func (a *app) applyPrefs(next prefs) (func() error, error) {
	return switchShortcuts(
		shortcutKeys(a.prefs), shortcutKeys(next),
		func(key string, action int) error {
			return mygo.GlobalShortcut.Register(key, a.shortcutActions()[action])
		}, mygo.GlobalShortcut.Unregister,
	)
}

// switchShortcuts replaces the keys together, allowing them to swap.
// Register remains the authority for key syntax and equivalent accelerators.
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
		if err := register(key, i); err != nil {
			for _, added := range next[:i] {
				unregister(added)
			}
			return noop, errors.Join(fmt.Errorf("%s快捷键用不了：%w", []string{"截图", "贴图", "上次区域", "活动窗口"}[i], err), restore())
		}
	}
	return func() error {
		for _, key := range next {
			unregister(key)
		}
		return restore()
	}, nil
}
