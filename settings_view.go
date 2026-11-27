package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"snipaste/internal/ax"
)

const (
	pageCapture = "capture"
	pageOutput  = "output"
	pageOCR     = "ocr"
	pageHistory = "history"
	pagePalette = "palette"
)

var settingsPages = [...]struct{ id, title, description string }{
	{pageCapture, "截图与拾取", "选择截图中包含的内容，以及悬停时的拾取方式。"},
	{pageOutput, "保存与导出", "设置保存位置、图像格式和文件名。"},
	{pageOCR, "文字与表格识别", "选择本地 OCR 与表格结构识别引擎，管理离线高精度模型包。"},
	{pageHistory, "截图历史", "管理本机截图记录的容量与保存内容。"},
	{pagePalette, "标注配色", "定制截图和贴图编辑器的 8 个工具栏色块。"},
	{pageAppKeys, "全局与菜单", "全局热键可在其他 App 中触发；菜单热键仅在 Snipaste 内生效。"},
	{pageCaptureKeys, "截图操作", "配置选区、拾取和输出。选区方向键可配合 ⇧ 加速、⌘ 移动。"},
	{pageAnnotKeys, "标注工具", "切换绘图工具、编辑标注及确认文字。"},
	{pagePinKeys, "贴图操作", "配置贴图窗口的编辑、变换和移动。按 ⇧ 可加速移动。"},
}

const (
	ocrLabelSystem = "系统快速引擎（免下载 + 视觉网格增强）"
	ocrLabelONNX   = "离线高精度引擎（PP-OCRv4 + SLANet_plus）"
)

func ocrEngineChoiceLabel(engine string) string {
	if engine == ocrEngineONNX {
		return ocrLabelONNX
	}
	return ocrLabelSystem
}

func ocrEngineFromLabel(label string) string {
	if label == ocrLabelONNX {
		return ocrEngineONNX
	}
	return ocrEngineSystem
}

type shortcutEdit struct {
	value string
	focus ui.Handle
}

func newSettings(a *app) *settings {
	s := &settings{
		app: a, draft: a.prefs, page: pageCapture, defaultDir: defaultSaveDir(),
		historyChoice: strconv.Itoa(a.prefs.HistoryLimit),
		ocrChoice:     ocrEngineChoiceLabel(a.prefs.OCREngine),
		shortcutDraft: make(map[string]*shortcutEdit, len(shortcutSpecs)),
	}
	s.refreshOCRStatus()
	for _, spec := range shortcutSpecs {
		s.shortcutDraft[spec.id] = &shortcutEdit{value: a.prefs.shortcut(spec.id)}
	}
	return s
}

func (s *settings) view(c *ui.Context) {
	theme := c.Theme()
	if active := s.shortcutDraft[s.recording]; active != nil {
		if active.focus.Focused(c) {
			s.recordFocused = true
		} else if s.recordFocused {
			s.recording = ""
		}
	}
	ui.Row(c).Fill().Children(func() {
		ui.Sidebar(c.Key("settings-nav"), &s.page, func() {
			ui.SidebarSection(c.Key("feature-settings"), "功能设置", nil, func() {
				for _, page := range settingsPages[:5] {
					ui.SidebarItem(c, page.id, nil, page.title)
				}
			})
			ui.SidebarSection(c.Key("shortcut-settings"), "快捷键", nil, func() {
				for _, page := range settingsPages[5:] {
					ui.SidebarItem(c, page.id, nil, page.title)
				}
			})
		}).Width(148).HeightPercent(100).OnChange(func() { s.recording = "" })
		ui.Box(c.Key("settings-divider")).Width(1).HeightPercent(100).Background(theme.Border)
		ui.Column(c.Key("settings-content")).Grow(1).MinWidth(0).HeightPercent(100).Padding(20).Gap(14).Children(func() {
			for _, page := range settingsPages {
				if page.id == s.page {
					ui.Column(c.Key("settings-heading")).Gap(5).Children(func() {
						ui.Text(c, page.title).FontSize(23).Bold()
						settingsNote(c, page.description)
					})
					break
				}
			}
			if s.isShortcutPage() {
				settingsNote(c, "选「录制」后按键，或输入如 CmdOrCtrl+Shift+A、F3。清空即可停用。")
			}
			ui.Scroll(c.Key("settings-scroll-" + s.page)).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c.Key("settings-page")).Gap(12).Children(func() {
					switch s.page {
					case pageCapture:
						s.capturePage(c)
					case pageOutput:
						s.outputPage(c)
					case pageOCR:
						s.ocrPage(c)
					case pageHistory:
						s.historyPage(c)
					case pagePalette:
						s.palettePage(c)
					default:
						s.shortcutPage(c)
					}
				})
			})
			if s.err != "" {
				ui.Text(c, s.err).FontSize(12).TextColor(theme.Danger)
			}
			ui.Box(c.Key("settings-footer-divider")).Height(1).Background(theme.Border)
			ui.Row(c.Key("settings-footer")).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Button(c.Key("settings-reset"), "恢复本页默认").Disabled(s.saving || s.picking).OnClick(s.resetPage)
				ui.Box(c.Key("footer-spacer")).Grow(1)
				ui.Button(c.Key("settings-close"), "关闭").Disabled(s.saving).OnClick(func() {
					if s.win != nil {
						s.win.Close()
					}
				})
				ui.PrimaryButton(c.Key("settings-save"), "保存全部").Disabled(s.saving || s.picking).OnClick(s.save)
			})
		})
	})
}

func settingsNote(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(12).TextColor(c.Theme().TextMuted)
}

func settingsCard(c *ui.Context, id, title string, content func()) {
	ui.Column(c.Key(id)).Padding(12).Gap(8).Radius(8).Background(c.Theme().Surface).Children(func() {
		ui.Text(c, title).Bold()
		content()
	})
}

func (s *settings) capturePage(c *ui.Context) {
	settingsCard(c, "capture-content", "画面", func() {
		ui.Checkbox(c.Key("include-cursor"), &s.draft.IncludeCursor, "截图包含鼠标指针").Disabled(s.saving)
	})
	settingsCard(c, "capture-picking", "拾取", func() {
		ui.Checkbox(c.Key("controls"), &s.draft.ControlPick, "识别窗口里的控件").Disabled(s.saving)
		if ax.Authorized() {
			settingsNote(c, "辅助功能已授权。控件层级的按键可在「截图操作」修改。")
		} else {
			settingsNote(c, "未授予辅助功能权限，目前只能拾取整个窗口。")
			ui.Button(c.Key("grant-accessibility"), "去授权…").Disabled(s.saving).OnClick(s.askAccessibility)
		}
	})
}

func (s *settings) outputPage(c *ui.Context) {
	settingsCard(c, "save-location", "保存目录", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			dir := s.draft.SaveDir
			if dir == "" {
				dir = s.defaultDir
			}
			ui.Text(c, dir).FontSize(12).MinWidth(0).Grow(1).SingleLine()
			ui.Button(c.Key("choose-dir"), "选择…").Disabled(s.saving || s.picking).OnClick(s.choose)
			ui.Button(c.Key("default-dir"), "默认").Disabled(s.saving || s.picking || s.draft.SaveDir == "").OnClick(func() { s.draft.SaveDir = "" })
		})
		ui.Checkbox(c.Key("auto-save"), &s.draft.AutoSave, "复制或贴图后自动保存").Disabled(s.saving)
	})
	settingsCard(c, "export", "文件格式与命名", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "默认导出格式").Grow(1)
			ui.Select(c.Key("output-format"), &s.draft.OutputFormat, outputFormats).Label("默认导出格式").Width(110).Disabled(s.saving)
		})
		ui.TextInput(c.Key("filename-template"), &s.draft.Filename).Label("文件名模板").Placeholder(defaultFilename).Disabled(s.saving)
		settingsNote(c, "文件名模板（不含扩展名）：{kind} {date} {time} {width} {height}。")
	})
}

func (s *settings) ocrPage(c *ui.Context) {
	settingsCard(c, "ocr-engine-card", "识别引擎", func() {
		choices := []string{ocrLabelSystem, ocrLabelONNX}
		ui.Select(c.Key("ocr-engine-select"), &s.ocrChoice, choices).Label("识别引擎").FillWidth().Disabled(s.saving || s.ocrBusy).
			OnChange(func() {
				s.draft.OCREngine = ocrEngineFromLabel(s.ocrChoice)
			})
		if s.draft.OCREngine == ocrEngineONNX && !s.ocrStatus.Ready {
			settingsNote(c, "尚未下载离线模型包：未安装前将自动回退到「系统快速引擎 + 视觉网格增强」。")
		} else if s.draft.OCREngine == ocrEngineONNX {
			settingsNote(c, "已启用离线高精度引擎：使用 PP-OCRv4 识别中英文与数字，使用 SLANet_plus 还原合并单元格与复杂表头，macOS 与 Windows 效果一致。")
		} else {
			settingsNote(c, "系统快速引擎免下载、响应快：结合去网格线、小字 2× 放大与漏字单元格补识，适合日常快速提取。")
		}
	})

	settingsCard(c, "ocr-models-card", "离线高精度模型包（PP-OCRv4 + SLANet_plus）", func() {
		if s.ocrStatus.Ready {
			ui.Text(c, fmt.Sprintf("状态：已安装（%.1f MB）", float64(s.ocrStatus.InstalledBytes)/(1024*1024))).FontSize(13).Bold()
		} else if !s.ocrStatus.PlatformSupported {
			ui.Text(c, "状态：当前平台暂不支持自动下载 ONNX Runtime").FontSize(13).TextColor(c.Theme().Danger)
		} else {
			ui.Text(c, fmt.Sprintf("状态：未安装（缺少 %d 个组件，总计约 35 MB，完全本地运行）", len(s.ocrStatus.MissingAssets))).FontSize(13)
		}
		if s.ocrStatus.Dir != "" {
			settingsNote(c, "存储路径："+s.ocrStatus.Dir)
		}
		ui.TextInput(c.Key("ocr-mirror"), &s.draft.ModelMirror).Label("可选镜像地址").
			Placeholder("默认自动回退 HuggingFace / hf-mirror / ModelScope，可自定义如 https://hf-mirror.com").
			Disabled(s.saving || s.ocrBusy)
		if s.ocrProgress != "" {
			ui.Text(c, s.ocrProgress).FontSize(12).TextColor(c.Theme().Accent)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if s.ocrBusy {
				ui.Button(c.Key("ocr-cancel"), "取消下载").OnClick(s.cancelONNXInstall)
			} else if !s.ocrStatus.Ready {
				ui.PrimaryButton(c.Key("ocr-download"), "下载并启用离线引擎…").Disabled(s.saving || !s.ocrStatus.PlatformSupported).OnClick(s.installONNXModels)
			} else {
				ui.Button(c.Key("ocr-recheck"), "重新检查").Disabled(s.saving).OnClick(func() {
					s.refreshOCRStatus()
					s.ocrProgress = "已刷新本地模型状态。"
				})
				ui.Button(c.Key("ocr-remove"), "删除离线模型").Disabled(s.saving).OnClick(s.removeONNXModels)
			}
		})
	})
}

func (s *settings) historyPage(c *ui.Context) {
	settingsCard(c, "retention", "保留范围", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "保留张数").Grow(1)
			choices := []string{"0", "20", "100", "500"}
			if limit := strconv.Itoa(s.draft.HistoryLimit); limit != "0" && limit != "20" && limit != "100" && limit != "500" {
				choices = append(choices, limit)
			}
			ui.Select(c.Key("history-retention"), &s.historyChoice, choices).Label("保留张数").Width(110).Disabled(s.saving).
				OnChange(func() { s.draft.HistoryLimit, _ = strconv.Atoi(s.historyChoice) })
		})
		settingsNote(c, "0 暂停记录；已有图片可在历史窗口清空。容量上限 256 MiB。")
	})
	settingsCard(c, "history-privacy", "保存内容", func() {
		ui.Checkbox(c.Key("flat-history"), &s.draft.FlatHistory, "仅保留合成图（不保留可编辑原图）").Disabled(s.saving)
		settingsNote(c, "可编辑工程包含模糊与遮挡下的原图。此选项不清理已有记录。")
	})
}

func (s *settings) palettePage(c *ui.Context) {
	settingsCard(c, "palette-card", "工具栏色块", func() {
		settingsNote(c, "输入 #RGB 或 #RRGGBB，例如 #FF6600；留空保留默认色。")
		colors := s.draft.swatches()
		for offset := 0; offset < len(palette); offset += 4 {
			ui.Row(c.Key(fmt.Sprintf("palette-row-%d", offset))).Gap(8).Children(func() {
				for index := offset; index < offset+4; index++ {
					ui.Column(c.Key(strconv.Itoa(index))).Gap(6).Grow(1).MinWidth(0).Children(func() {
						ui.Box(c.Key("swatch")).Height(30).Radius(5).Background(colors[index]).Border(1, c.Theme().Border)
						swatch := palette[index]
						ui.TextInput(c.Key(fmt.Sprintf("palette-%d", index)), &s.draft.CustomColors[index]).
							Label(fmt.Sprintf("第 %d 个色块", index+1)).
							Placeholder(fmt.Sprintf("#%02X%02X%02X", swatch.R, swatch.G, swatch.B)).MinWidth(0).Disabled(s.saving)
					})
				}
			})
		}
	})
}

func (s *settings) isShortcutPage() bool {
	return strings.HasSuffix(s.page, "-keys")
}

func (s *settings) shortcutPage(c *ui.Context) {
	switch s.page {
	case pageAppKeys:
		settingsCard(c, "global", "系统全局", func() {
			s.shortcutRows(c, func(spec shortcutSpec) bool { return spec.scope == scopeGlobal })
		})
		settingsCard(c, "menu", "应用内", func() {
			s.shortcutRows(c, func(spec shortcutSpec) bool { return spec.scope != scopeGlobal })
		})
	case pageCaptureKeys:
		settingsCard(c, "capture-output-keys", "确认与输出", func() {
			s.shortcutRows(c, func(spec shortcutSpec) bool { return captureOutputKey(spec.id) })
		})
		settingsCard(c, "capture-region-keys", "选区、拾取与历史", func() {
			s.shortcutRows(c, func(spec shortcutSpec) bool { return !captureOutputKey(spec.id) })
		})
	case pageAnnotKeys:
		settingsCard(c, "annot-edit-keys", "编辑标注", func() {
			s.shortcutRows(c, func(spec shortcutSpec) bool { return !isToolKey(spec.id) })
		})
		settingsCard(c, "annot-tool-keys", "切换工具", func() {
			s.shortcutRows(c, func(spec shortcutSpec) bool { return isToolKey(spec.id) })
		})
	case pagePinKeys:
		settingsCard(c, "pin-key-bindings", "贴图窗口", func() { s.shortcutRows(c, nil) })
	}
}

func captureOutputKey(id string) bool {
	switch id {
	case "confirm", "cancel", "copy", "save", "quick-save", "pin", "print", "scroll", "quick-access", "understand", "recognize":
		return true
	}
	return false
}

func (s *settings) shortcutRows(c *ui.Context, include func(shortcutSpec) bool) {
	for _, spec := range shortcutSpecs {
		if spec.page != s.page || include != nil && !include(spec) {
			continue
		}
		ui.Row(c.Key("row-" + spec.id)).AlignItems(ui.Center).Gap(8).Children(func() {
			edit := s.shortcutDraft[spec.id]
			ui.Text(c, spec.label).Grow(1).MinWidth(0)
			ui.TextInput(c.Key(spec.id), &edit.value).Label(spec.label + "快捷键").
				Placeholder("未绑定").Width(168).Disabled(s.saving)
			button, label, accessible := ui.Button, "录制", "录制"+spec.label+"快捷键"
			if s.recording == spec.id {
				button, label, accessible = ui.PrimaryButton, "按键…", "正在录制"+spec.label+"快捷键"
			}
			record := button(c.Key("record-"+spec.id), label).Label(accessible).Bind(&edit.focus).Width(60).Disabled(s.saving).
				OnClick(func() {
					s.err = ""
					if s.recording == spec.id {
						s.recording = ""
					} else {
						s.recording = spec.id
						s.recordFocused = false
						edit.focus.Focus(c)
					}
				})
			if s.recording == spec.id {
				record.HandleInput(func(event ui.InputEvent) bool {
					if event.Kind != ui.InputKeyDown {
						return false
					}
					key := inputKey(event)
					if name := shortcutKeyName(key); name != "" && !event.Repeat {
						s.recordShortcut(keyChord{mods: event.Mods, key: key, name: name}.format(false))
					}
					return true
				})
			}
		})
	}
}

func (s *settings) recordShortcut(value string) {
	if field := s.shortcutDraft[s.recording]; field != nil {
		field.value = value
		s.recording = ""
		if s.win != nil {
			s.win.Invalidate()
		}
	}
}

func (s *settings) resetPage() {
	defaults := defaultPrefs()
	switch s.page {
	case pageCapture:
		s.draft.IncludeCursor, s.draft.ControlPick = defaults.IncludeCursor, defaults.ControlPick
	case pageOutput:
		s.draft.SaveDir, s.draft.AutoSave = defaults.SaveDir, defaults.AutoSave
		s.draft.OutputFormat, s.draft.Filename = defaults.OutputFormat, defaults.Filename
	case pageOCR:
		s.draft.OCREngine, s.draft.ModelMirror = defaults.OCREngine, defaults.ModelMirror
		s.ocrChoice = ocrEngineChoiceLabel(defaults.OCREngine)
	case pageHistory:
		s.draft.HistoryLimit, s.draft.FlatHistory = defaults.HistoryLimit, defaults.FlatHistory
		s.historyChoice = strconv.Itoa(defaults.HistoryLimit)
	case pagePalette:
		s.draft.CustomColors = defaults.CustomColors
	default:
		for _, spec := range shortcutSpecs {
			if spec.page == s.page {
				s.shortcutDraft[spec.id].value = spec.initial
			}
		}
	}
	s.err, s.recording = "", ""
}
