package app

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/ax"
	"pinweld/internal/ocr"
)

const (
	pageGeneral  = "general"
	pageCapture  = "capture"
	pageBeautify = "beautify"
	pageToolbar  = "toolbar"
	pageOutput   = "output"
	pageOCR      = "ocr"
	pagePrivacy  = "privacy"
	pageHistory  = "history"
	pagePalette  = "palette"
	pageUpdate   = "update"
)

const (
	sectionFeature = "feature"
	sectionKeys    = "keys"
)

var settingsPages = [...]struct{ id, section, title, description string }{
	{pageGeneral, sectionFeature, "通用", ""},
	{pageCapture, sectionFeature, "截图与拾取", "选择截图中包含的内容，以及悬停时的拾取方式。"},
	{pageBeautify, sectionFeature, "截图美化", "配置留白、圆角、柔和阴影与背景；截图后在工具栏中手动开启，仅影响该次截图的复制与保存。"},
	{pageToolbar, sectionFeature, "截图工具栏", "勾选主栏工具并拖拽或点上下键调整顺序；未勾选的项自动收入「更多」。"},
	{pageOutput, sectionFeature, "保存与导出", "设置保存位置、图像格式和文件名。"},
	{pageOCR, sectionFeature, "文字与表格识别", "选择本地识别方式，管理高精度离线识别文件。"},
	{pagePrivacy, sectionFeature, "隐私打码", "选择一键隐私打码需要识别和遮挡的内容。"},
	{pageHistory, sectionFeature, "截图历史", "管理本机截图记录的容量与保存内容。"},
	{pagePalette, sectionFeature, "标注配色", "定制截图和贴图编辑器的 8 个工具栏色块。"},
	{pageUpdate, sectionFeature, "检查更新", "自动检测新版本，支持应用内直接更新或手动下载安装包。"},
	{pageAppKeys, sectionKeys, "全局与应用内", "全局快捷键可在其他应用内触发；应用内快捷键仅在 Pinweld 中生效。"},
	{pageCaptureKeys, sectionKeys, "截图操作", ""},
	{pageAnnotKeys, sectionKeys, "标注工具", "切换绘图工具、编辑标注及确认文字。"},
	{pagePinKeys, sectionKeys, "贴图操作", ""},
}

func settingsPageDescription(id, fallback string) string {
	switch id {
	case pageCaptureKeys:
		if runtime.GOOS == "darwin" {
			return "配置选区、拾取和输出。选区方向键可配合 ⇧ 加速、⌘ 移动。"
		}
		return "配置选区、拾取和输出。选区方向键可配合 Shift 加速、Ctrl 移动。"
	case pagePinKeys:
		if runtime.GOOS == "darwin" {
			return "配置贴图窗口的编辑、变换和移动。按 ⇧ 可加速移动。"
		}
		return "配置贴图窗口的编辑、变换和移动。按 Shift 可加速移动。"
	default:
		return fallback
	}
}

const (
	ocrLabelSystem = "快速识别（无需下载）"
	ocrLabelONNX   = "高精度离线识别"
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
		app: a, draft: a.prefs, page: pageGeneral, defaultDir: defaultSaveDir(),
		historyChoice:    strconv.Itoa(a.prefs.HistoryLimit),
		ocrChoice:        ocrEngineChoiceLabel(a.prefs.OCREngine),
		shortcutDraft:    make(map[string]*shortcutEdit, len(shortcutSpecs)),
		toolbarOrder:     a.prefs.toolbarOrder(),
		autoCheckUpdates: a.prefs.autoCheckUpdate(),
	}
	s.refreshOCRStatus()
	for _, spec := range shortcutSpecs {
		s.shortcutDraft[spec.id] = &shortcutEdit{value: formatShortcutDisplay(a.prefs.shortcut(spec.id))}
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
				for _, page := range settingsPages {
					if page.section == sectionFeature {
						ui.SidebarItem(c, page.id, nil, page.title)
					}
				}
			})
			ui.SidebarSection(c.Key("shortcut-settings"), "快捷键", nil, func() {
				for _, page := range settingsPages {
					if page.section == sectionKeys {
						ui.SidebarItem(c, page.id, nil, page.title)
					}
				}
			})
		}).Width(148).HeightPercent(100).OnChange(func() { s.recording = "" })
		ui.Box(c.Key("settings-divider")).Width(1).HeightPercent(100).Background(theme.Border)
		ui.Column(c.Key("settings-content")).Grow(1).MinWidth(0).HeightPercent(100).Padding(20).Gap(14).Children(func() {
			for _, page := range settingsPages {
				if page.id == s.page {
					ui.Column(c.Key("settings-heading")).Gap(5).Children(func() {
						ui.Text(c, page.title).FontSize(23).Bold()
						if description := settingsPageDescription(page.id, page.description); description != "" {
							settingsNote(c, description)
						}
					})
					break
				}
			}
			if s.isShortcutPage() {
				settingsNote(c, fmt.Sprintf("点「录制」后直接按键，或输入如 %s、F3。清空即可停用。", shortcutExample()))
			}
			ui.Scroll(c.Key("settings-scroll-" + s.page)).Grow(1).MinHeight(0).Children(func() {
				ui.Column(c.Key("settings-page")).Gap(12).Children(func() {
					switch s.page {
					case pageGeneral:
						s.generalPage(c)
					case pageCapture:
						s.capturePage(c)
					case pageBeautify:
						s.beautifyPage(c)
					case pageToolbar:
						s.toolbarPage(c)
					case pageOutput:
						s.outputPage(c)
					case pageOCR:
						s.ocrPage(c)
					case pagePrivacy:
						s.privacyPage(c)
					case pageHistory:
						s.historyPage(c)
					case pagePalette:
						s.palettePage(c)
					case pageUpdate:
						s.updatePage(c)
					default:
						s.shortcutPage(c)
					}
				})
			})
			if s.err != "" {
				ui.Text(c, s.err).FontSize(12).TextColor(theme.Danger)
			}
			ui.Box(c.Key("settings-footer-divider")).Height(1).Background(theme.Border)
			dirty := s.dirty()
			if dirty {
				s.saved = false
			}
			ui.Row(c.Key("settings-footer")).AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Button(c.Key("settings-reset"), "恢复本页默认").Disabled(s.saving || s.picking).OnClick(s.resetPage)
				ui.Box(c.Key("footer-spacer")).Grow(1)
				// The save button lights up only while a draft differs from the
				// settings in use; otherwise it stays gray.
				if s.saved && !dirty {
					settingsNote(c, "已保存")
				}
				ui.Button(c.Key("settings-close"), "关闭").Disabled(s.saving).OnClick(func() {
					if s.win != nil {
						s.win.Close()
					}
				})
				if dirty && !s.saving && !s.picking {
					ui.PrimaryButton(c.Key("settings-save"), "保存全部").OnClick(s.save)
				} else {
					ui.Button(c.Key("settings-save"), "保存全部").
						Padding(theme.Space(1.5)-1, theme.Space(3.5)-1).
						Disabled(true)
				}
			})
			s.app.bindWindowMenuShortcuts(c)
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

func (s *settings) generalPage(c *ui.Context) {
	settingsCard(c, "startup", "启动", func() {
		ui.Checkbox(c.Key("open-at-login"), &s.openAtLogin, "开机自启动").Disabled(s.saving)
		if runtime.GOOS == "windows" && (adminAccount() || s.draft.RunAsAdmin) {
			ui.Checkbox(c.Key("run-as-admin"), &s.draft.RunAsAdmin, "管理员启动").Disabled(s.saving)
		}
	})
	if runtime.GOOS == "windows" {
		settingsCard(c, "windows-ink", "数位笔", func() {
			ui.Checkbox(c.Key("pen-barrel-eraser"), &s.draft.PenBarrelErases, "按住笔侧键并落笔时使用橡皮擦").Disabled(s.saving)
			settingsNote(c, "橡皮擦和画笔的按键可在「标注工具」中修改。数位板按键可在驱动中映射到这些快捷键。")
		})
	}
}

func (s *settings) capturePage(c *ui.Context) {
	settingsCard(c, "capture-content", "画面", func() {
		ui.Checkbox(c.Key("include-cursor"), &s.draft.IncludeCursor, "截图包含鼠标指针").Disabled(s.saving)
	})
	settingsCard(c, "capture-picking", "拾取", func() {
		if !ax.Supported() {
			settingsNote(c, "当前系统自动支持整个窗口拾取，无需额外授予辅助功能权限。")
			return
		}
		ui.Checkbox(c.Key("controls"), &s.draft.ControlPick, "识别窗口里的控件").Disabled(s.saving)
		if ax.Authorized() {
			settingsNote(c, "辅助功能已授权。控件层级的按键可在「截图操作」修改。")
		} else {
			settingsNote(c, "未授予辅助功能权限，目前只能拾取整个窗口。")
			ui.Button(c.Key("grant-accessibility"), "去授权…").Disabled(s.saving).OnClick(askAccessibility)
		}
	})
}

func (s *settings) beautifyPage(c *ui.Context) {
	b := &s.draft.Beautify
	settingsCard(c, "beautify-preview", "预览", func() {
		s.beautifyPreview(c, *b)
	})
	settingsCard(c, "beautify-layout", "留白、圆角与阴影", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "留白").Width(64)
			ui.StepSlider(c.Key("beautify-padding"), &b.Padding, beautifyMinPadding, beautifyMaxPadding, 2).Label("留白").Grow(1)
			ui.Text(c, fmt.Sprintf("%d pt", int(b.Padding))).Width(52).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "圆角").Width(64)
			ui.StepSlider(c.Key("beautify-radius"), &b.Radius, beautifyMinRadius, beautifyMaxRadius, 1).Label("圆角").Grow(1)
			ui.Text(c, fmt.Sprintf("%d pt", int(b.Radius))).Width(52).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		shadow := (*float64)(&b.Shadow)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "阴影").Width(64)
			ui.StepSlider(c.Key("beautify-shadow"), shadow, beautifyMinShadow, beautifyMaxShadow, 1).Label("阴影").Grow(1)
			ui.Text(c, fmt.Sprintf("%d%%", int(b.Shadow))).Width(52).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		settingsNote(c, "留白与圆角按点计算；阴影越深，图片下方留出的过渡空间也越大。")
	})
	settingsCard(c, "beautify-background", "背景", func() {
		for offset := 0; offset < len(beautifyPresets); offset += 5 {
			ui.Row(c.Key(fmt.Sprintf("beautify-presets-%d", offset))).Gap(8).Children(func() {
				for index := offset; index < offset+5; index++ {
					if index >= len(beautifyPresets) {
						ui.Box(c.Key(fmt.Sprintf("beautify-preset-filler-%d", index))).Grow(1)
						continue
					}
					preset := beautifyPresets[index]
					selected := b.Background == preset.id
					border, width := c.Theme().Border, float32(1)
					if selected {
						border, width = c.Theme().Accent, 2
					}
					ui.Column(c.Key("beautify-preset-" + preset.id)).Gap(4).Grow(1).MinWidth(0).Children(func() {
						ui.Box(c.Key("beautify-swatch-"+preset.id)).Height(38).Radius(6).Gradient(preset.from, preset.to, 135).
							Border(width, border).Label(preset.name).Cursor(ui.CursorPointer).
							OnClick(func() {
								b.Background = preset.id
							})
						ui.Text(c, preset.name).FontSize(11).TextColor(c.Theme().TextMuted)
					})
				}
			})
		}
		ui.Row(c.Key("beautify-extra-backgrounds")).Gap(8).AlignItems(ui.Start).Children(func() {
			transparentBorder, transparentWidth := c.Theme().Border, float32(1)
			if b.Background == beautifyBackgroundTransparent {
				transparentBorder, transparentWidth = c.Theme().Accent, 2
			}
			ui.Column(c.Key("beautify-preset-transparent")).Gap(4).Grow(1).MinWidth(0).Children(func() {
				ui.Box(c.Key("beautify-swatch-transparent")).Height(38).Radius(6).
					Border(transparentWidth, transparentBorder).Clip().Label("透明").Cursor(ui.CursorPointer).
					OnClick(func() {
						b.Background = beautifyBackgroundTransparent
					}).Children(func() {
					ui.Box(c.Key("beautify-swatch-transparent-grid")).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
						paintCheckerboard(p, r, 7)
					})
				})
				ui.Text(c, "透明").FontSize(11).TextColor(c.Theme().TextMuted)
			})
			swatch := ui.Color{R: 0xEF, G: 0xF2, B: 0xF7, A: 255}
			if parsed, ok := parseHexColor(b.Color); ok {
				swatch = parsed
			}
			selected := b.Background == beautifyBackgroundCustom
			border, width := c.Theme().Border, float32(1)
			if selected {
				border, width = c.Theme().Accent, 2
			}
			ui.Column(c.Key("beautify-preset-custom")).Gap(4).Grow(4).Basis(24).MinWidth(0).Children(func() {
				ui.Row(c.Key("beautify-custom-row")).Height(38).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c.Key("beautify-swatch-custom")).Size(38, 38).Radius(6).Background(swatch).Border(width, border).
						Label("自定义背景色").Cursor(ui.CursorPointer).OnClick(func() {
						b.Background = beautifyBackgroundCustom
						if _, ok := parseHexColor(b.Color); !ok {
							b.Color = "#EAF2FE"
						}
					})
					ui.TextInput(c.Key("beautify-color"), &b.Color).Label("自定义背景色").Placeholder("#EAF2FE").Grow(1).Disabled(s.saving).
						OnChange(func() { b.Background = beautifyBackgroundCustom })
				})
				ui.Text(c, "自定义背景色").FontSize(11).TextColor(c.Theme().TextMuted)
			})
		})
		settingsNote(c, "点击色块即可切换渐变或透明背景；自定义背景支持 #RGB 与 #RRGGBB。")
	})
}

// The miniature of the beautify settings preview: a fixed height, and the
// least room the stand-in window needs inside its frame.
const (
	beautifyPreviewHeight  float32 = 190
	beautifyPreviewMinCard float32 = 106
)

// beautifyPreviewPadding keeps the preview's margin inside its fixed frame:
// however large a padding the draft asks for, the stand-in window shrinks
// rather than spilling out of its card.
func beautifyPreviewPadding(padding float64) float32 {
	available := max((beautifyPreviewHeight-beautifyPreviewMinCard)/2, 2)
	return min(max(float32(padding)*0.45, 4), available)
}

// beautifyPreview draws a miniature of the output: the same paper, margin,
// rounded corners and shadow, around a stand-in window.
func (s *settings) beautifyPreview(c *ui.Context, b beautifyPrefs) {
	transparent := b.Background == beautifyBackgroundTransparent
	from, to := b.colors()
	padding := beautifyPreviewPadding(b.Padding)
	radius := min(max(float32(b.Radius)*0.7, 0), 22)
	level := min(max(float64(b.Shadow)/beautifyMaxShadow, 0), 1)
	canvas := ui.Box(c.Key("beautify-preview-canvas")).Height(beautifyPreviewHeight).Radius(8).Clip()
	if transparent {
		canvas.Border(1, c.Theme().Border)
	} else {
		canvas.Gradient(from, to, 135)
	}
	canvas.Children(func() {
		frame := ui.Column(c).Fill().Padding(padding)
		if transparent {
			frame.Draw(func(p *ui.Painter, r ui.Rect) {
				paintCheckerboard(p, r, 10)
			})
		}
		frame.Children(func() {
			card := ui.Box(c.Key("beautify-preview-card")).Fill().Radius(radius).Background(ui.RGB(255, 255, 255))
			if level > 0 {
				card.Shadow(0, max(3, 2+float32(level)*6), max(8, 6+float32(level)*20), 0, ui.RGBA(0, 0, 0, 0.12+0.34*float32(level)))
			}
			card.Children(func() {
				// The window's contents stay inside the rounded corners, however
				// small the frame leaves the card.
				ui.Box(c.Key("beautify-preview-inner")).Fill().ClipInset(0, 0, 0, 0, radius).Children(func() {
					ui.Column(c).Fill().Padding(12).Gap(7).Children(func() {
						ui.Row(c).Gap(5).Children(func() {
							ui.Box(c).Size(7, 7).Radius(4).Background(ui.RGB(0xF2, 0x6B, 0x5E))
							ui.Box(c).Size(7, 7).Radius(4).Background(ui.RGB(0xF5, 0xBE, 0x4F))
							ui.Box(c).Size(7, 7).Radius(4).Background(ui.RGB(0x5F, 0xC4, 0x54))
						})
						ui.Box(c).Height(6).WidthPercent(46).Radius(3).Background(ui.RGB(0xDC, 0xE3, 0xEE))
						ui.Box(c).Height(6).WidthPercent(82).Radius(3).Background(ui.RGB(0xEC, 0xF0, 0xF6))
						ui.Box(c).Height(6).WidthPercent(68).Radius(3).Background(ui.RGB(0xEC, 0xF0, 0xF6))
						ui.Box(c).Grow(1).MinHeight(0)
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Height(18).WidthPercent(28).Radius(5).Background(ui.RGB(0xE8, 0xF0, 0xFE))
							ui.Box(c).Grow(1)
							ui.Box(c).Height(18).WidthPercent(20).Radius(5).Background(ui.RGB(0x12, 0x7B, 0xEE))
						})
					})
				})
			})
		})
	})
}

func paintCheckerboard(p *ui.Painter, r ui.Rect, cell float32) {
	if r.W <= 0 || r.H <= 0 || cell <= 0 {
		return
	}
	p.Fill(r, boardCheckerA, 0)
	maxX, maxY := r.X+r.W, r.Y+r.H
	for row, y := 0, r.Y; y < maxY; row, y = row+1, y+cell {
		h := min(cell, maxY-y)
		for col, x := 0, r.X; x < maxX; col, x = col+1, x+cell {
			if (row+col)%2 == 1 {
				p.Fill(ui.Rect{X: x, Y: y, W: min(cell, maxX-x), H: h}, boardCheckerB, 0)
			}
		}
	}
}

type toolbarDragPayload struct {
	id toolbarID
}

func toolbarOrderIconButton(c *ui.Context, key, label string, glyph icon, theme *ui.Theme, disabled bool, onClick func()) {
	fg := theme.Text
	if disabled {
		fg = theme.TextMuted
	}
	ui.Button(c.Key(key), "").
		Label(label).
		Padding(0).
		Size(28, 28).
		Disabled(disabled).
		OnClick(onClick).
		Children(func() {
			ui.Box(c.Key(key+"-icon")).Size(16, 16).Draw(func(p *ui.Painter, r ui.Rect) {
				paintIconSized(p, r, glyph, fg, 14)
			})
		})
}

func (s *settings) toolbarPage(c *ui.Context) {
	inMain := make(map[toolbarID]bool, len(s.toolbarOrder))
	for _, id := range s.toolbarOrder {
		inMain[id] = true
	}
	hiddenEntries := make([]toolbarEntry, 0, len(toolbarCatalog))
	for _, entry := range toolbarCatalog {
		if entry.settings && !inMain[entry.id] {
			hiddenEntries = append(hiddenEntries, entry)
		}
	}

	settingsCard(c, "toolbar-presets", "预设", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Button(c.Key("toolbar-preset-compact"), "恢复默认精简").Disabled(s.saving).OnClick(func() {
				s.toolbarOrder = defaultToolbarOrder()
			})
			ui.Button(c.Key("toolbar-preset-all"), "显示全部").Disabled(s.saving).OnClick(func() {
				s.toolbarOrder = allToolbarOrder()
			})
			ui.Text(c, fmt.Sprintf("主栏 %d 项 · 更多 %d 项", len(s.toolbarOrder), len(hiddenEntries))).FontSize(12).TextColor(c.Theme().TextMuted)
		})
		settingsNote(c, "选择和复制始终保留，复制固定在最右端；贴图编辑时自动由「完成编辑」替代复制。")
	})

	settingsCard(c, "toolbar-main-order", "主工具栏顺序（从左到右）", func() {
		settingsNote(c, "拖动手柄调整顺序，或使用 ↑ / ↓ 微调；点击「移至更多」可收起该工具。")
		theme := c.Theme()
		order := slices.Clone(s.toolbarOrder)
		for index, id := range order {
			entry, ok := toolbarEntryByID(id)
			if !ok {
				continue
			}
			terminal := id == tbiCopy
			row := ui.Row(c.Key("toolbar-order-"+string(id))).
				AlignItems(ui.Center).
				Gap(8).
				Padding(5, 8).
				Radius(6).
				Background(theme.Background).
				Border(1, theme.Border)
			if !s.saving {
				if !terminal {
					row.Drag(toolbarDragPayload{id: id}).Cursor(ui.CursorGrab)
				}
				if dragged, over := ui.DragOver[toolbarDragPayload](row); over && dragged.id != id {
					row.Border(1.5, theme.Accent)
				}
				if dropped, ok := ui.Drop[toolbarDragPayload](row); ok && dropped.id != id {
					if from := slices.Index(s.toolbarOrder, dropped.id); from >= 0 {
						if to := slices.Index(s.toolbarOrder, id); to >= 0 {
							s.toolbarOrder = moveToolbarItem(s.toolbarOrder, from, to)
						}
					}
				}
			}
			row.Children(func() {
				ui.Text(c, "⋮⋮").FontSize(12).TextColor(theme.TextMuted)
				iconColor := theme.Text
				ui.Box(c.Key("toolbar-icon-"+string(id))).Size(18, 18).Draw(func(p *ui.Painter, r ui.Rect) {
					paintToolbarIcon(p, r, entry.icon(), iconColor)
				})
				ui.Text(c, entry.label()).Grow(1).MinWidth(0)
				ui.Text(c, entry.group.categoryLabel()).FontSize(11).TextColor(theme.TextMuted)
				if entry.mandatory {
					ui.Text(c, "必选").FontSize(11).TextColor(theme.TextMuted)
				}
				toolbarOrderIconButton(c, "toolbar-up-"+string(id), "上移"+entry.label(), iconArrowUp, theme, s.saving || index == 0 || terminal, func() {
					if pos := slices.Index(s.toolbarOrder, id); pos > 0 {
						s.toolbarOrder = moveToolbarItem(s.toolbarOrder, pos, pos-1)
					}
				})
				last := index == len(order)-1 || index+1 < len(order) && order[index+1] == tbiCopy
				toolbarOrderIconButton(c, "toolbar-down-"+string(id), "下移"+entry.label(), iconArrowDown, theme, s.saving || last, func() {
					if pos := slices.Index(s.toolbarOrder, id); pos >= 0 && pos < len(s.toolbarOrder)-1 {
						s.toolbarOrder = moveToolbarItem(s.toolbarOrder, pos, pos+1)
					}
				})
				if !entry.mandatory {
					ui.Button(c.Key("toolbar-hide-"+string(id)), "移至更多").
						Label("移至更多：" + entry.label()).
						Disabled(s.saving).
						OnClick(func() {
							s.toolbarOrder = removeToolbarItem(s.toolbarOrder, id)
						})
				} else {
					ui.Box(c.Key("toolbar-hide-placeholder-" + string(id))).Width(72)
				}
			})
		}
	})

	settingsCard(c, "toolbar-hidden", "「更多」中的工具", func() {
		if len(hiddenEntries) == 0 {
			settingsNote(c, "全部工具已显示在主工具栏。")
			return
		}
		settingsNote(c, "勾选可将工具加入主工具栏并参与排序。")
		theme := c.Theme()
		for offset := 0; offset < len(hiddenEntries); offset += 2 {
			ui.Row(c.Key(fmt.Sprintf("toolbar-hidden-row-%d", offset))).Gap(12).Children(func() {
				for col := 0; col < 2; col++ {
					idx := offset + col
					if idx >= len(hiddenEntries) {
						ui.Box(c.Key(fmt.Sprintf("toolbar-hidden-empty-%d", idx))).Grow(1).MinWidth(0)
						continue
					}
					entry := hiddenEntries[idx]
					checked := false
					ui.Row(c.Key("toolbar-cell-" + string(entry.id))).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Children(func() {
						iconColor := theme.TextMuted
						ui.Box(c.Key("toolbar-hidden-icon-"+string(entry.id))).Size(16, 16).Draw(func(p *ui.Painter, r ui.Rect) {
							paintToolbarIcon(p, r, entry.icon(), iconColor)
						})
						ui.Checkbox(c.Key("toolbar-toggle-"+string(entry.id)), &checked, entry.label()).
							Disabled(s.saving).
							OnChange(func() {
								if checked {
									s.toolbarOrder = addToolbarItem(s.toolbarOrder, entry.id)
								}
							})
					})
				}
			})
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
		settingsNote(c, "默认示例：{kind}_{date}_{time}（不含扩展名）。可用占位符：{kind}、{date}、{time}、{width}、{height}。")
	})
}

func (s *settings) ocrPage(c *ui.Context) {
	settingsCard(c, "ocr-engine-card", "识别方式", func() {
		if !ocr.SystemSupported() {
			ui.Text(c, ocrLabelONNX).FontSize(13).Bold()
			if !s.ocrStatus.Ready {
				settingsNote(c, "当前系统没有内置文字识别，请先在下方下载离线识别文件以启用文字与表格识别。")
			} else {
				settingsNote(c, "已启用高精度离线识别：中英文、数字和复杂表格都在本机处理。")
			}
			return
		}
		choices := []string{ocrLabelSystem, ocrLabelONNX}
		ui.Select(c.Key("ocr-engine-select"), &s.ocrChoice, choices).Label("识别方式").FillWidth().Disabled(s.saving || s.ocrBusy).
			OnChange(func() {
				s.draft.OCREngine = ocrEngineFromLabel(s.ocrChoice)
			})
		if s.draft.OCREngine == ocrEngineONNX && !s.ocrStatus.Ready {
			settingsNote(c, "尚未下载离线识别文件：安装前会使用快速识别。")
		} else if s.draft.OCREngine == ocrEngineONNX {
			settingsNote(c, "已启用高精度离线识别：中英文、数字和复杂表格都在本机处理。")
		} else {
			settingsNote(c, "快速识别无需下载，适合日常提取文字和表格。")
		}
	})

	settingsCard(c, "ocr-models-card", "离线识别文件", func() {
		if s.ocrStatus.Ready {
			ui.Text(c, fmt.Sprintf("状态：已安装（%.1f MB）", float64(s.ocrStatus.InstalledBytes)/(1024*1024))).FontSize(13).Bold()
		} else if !s.ocrStatus.PlatformSupported {
			ui.Text(c, "状态：当前系统暂不支持自动下载离线识别文件").FontSize(13).TextColor(c.Theme().Danger)
		} else {
			ui.Text(c, fmt.Sprintf("状态：未安装（缺少 %d 个文件，总计约 35 MB，完全本地运行）", len(s.ocrStatus.MissingAssets))).FontSize(13)
		}
		if s.ocrStatus.Dir != "" {
			settingsNote(c, "存储路径："+s.ocrStatus.Dir)
		}
		ui.TextInput(c.Key("ocr-mirror"), &s.draft.ModelMirror).Label("可选镜像地址").
			Placeholder("默认自动选择下载地址，也可填写自定义镜像").
			Disabled(s.saving || s.ocrBusy)
		if s.ocrProgress != "" {
			ui.Text(c, s.ocrProgress).FontSize(12).TextColor(c.Theme().Accent)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if s.ocrBusy {
				ui.Button(c.Key("ocr-cancel"), "取消下载").OnClick(s.cancelONNXInstall)
			} else if !s.ocrStatus.Ready {
				ui.PrimaryButton(c.Key("ocr-download"), "下载并启用离线识别…").Disabled(s.saving || !s.ocrStatus.PlatformSupported).OnClick(s.installONNXModels)
			} else {
				ui.Button(c.Key("ocr-recheck"), "重新检查").Disabled(s.saving).OnClick(func() {
					s.refreshOCRStatus()
					s.ocrProgress = "已刷新本地文件状态。"
				})
				ui.Button(c.Key("ocr-remove"), "删除离线识别文件").Disabled(s.saving).OnClick(s.removeONNXModels)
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
		settingsNote(c, "0 暂停记录；已有图片可在历史窗口清空。容量上限 256 MB。")
	})
	settingsCard(c, "history-privacy", "保存内容", func() {
		ui.Checkbox(c.Key("flat-history"), &s.draft.FlatHistory, "仅保留合成图（不保留可编辑原图）").Disabled(s.saving)
		settingsNote(c, "可编辑原图会保留模糊与遮挡下的内容。此选项不清理已有记录。")
	})
}

func (s *settings) privacyPage(c *ui.Context) {
	settingsCard(c, "privacy-categories", "自动遮挡内容", func() {
		p := &s.draft.Privacy
		ui.Checkbox(c.Key("privacy-email"), &p.Email, "邮箱地址").Disabled(s.saving)
		ui.Checkbox(c.Key("privacy-phone"), &p.Phone, "电话号码（含手机号）").Disabled(s.saving)
		ui.Checkbox(c.Key("privacy-id"), &p.ID, "身份证号码").Disabled(s.saving)
		ui.Checkbox(c.Key("privacy-card"), &p.Card, "银行卡号").Disabled(s.saving)
		ui.Checkbox(c.Key("privacy-face"), &p.Face, "人脸").Disabled(s.saving || !ocr.FaceSupported())
		ui.Checkbox(c.Key("privacy-qr"), &p.QR, "二维码").Disabled(s.saving || !ocr.BarcodeSupported())
		ui.Checkbox(c.Key("privacy-barcode"), &p.Barcode, "其他条码").Disabled(s.saving || !ocr.BarcodeSupported())
		if !ocr.FaceSupported() || !ocr.BarcodeSupported() {
			settingsNote(c, "灰色选项在当前系统上不可用。")
		}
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

func (s *settings) updateController() *updateController {
	if s.app == nil {
		return nil
	}
	if s.app.updater == nil {
		s.app.updater = newUpdateController(s.app)
	}
	return s.app.updater
}

func (s *settings) updatePage(c *ui.Context) {
	ctrl := s.updateController()
	snap := updateStatusSnapshot{CurrentVersion: currentAppVersion()}
	if ctrl != nil {
		snap = ctrl.snapshot()
	}

	settingsCard(c, "update-status", "版本状态", func() {
		ui.Text(c.Key("update-current-version"), "当前版本："+formatVersionTag(snap.CurrentVersion))
		switch {
		case snap.InstalledVersion != "":
			settingsNote(c, fmt.Sprintf("新版本 %s 已安装完成，重启应用后生效。", formatVersionTag(snap.InstalledVersion)))
		case snap.AvailableVersion != "":
			settingsNote(c, fmt.Sprintf("发现新版本 %s，可点击下方按钮查看详情并更新。", formatVersionTag(snap.AvailableVersion)))
		case snap.Checking:
			settingsNote(c, "正在检查更新…")
		case !snap.LastCheckAt.IsZero():
			settingsNote(c, "上次检查时间："+snap.LastCheckAt.Local().Format("2006-01-02 15:04"))
		default:
			settingsNote(c, "尚未检查过更新。")
		}
		ui.Row(c.Key("update-status-actions")).Gap(8).AlignItems(ui.Center).Children(func() {
			if snap.InstalledVersion != "" {
				ui.PrimaryButton(c.Key("settings-relaunch-update"), "立即重启生效").Disabled(s.saving).OnClick(func() {
					if ctrl != nil {
						ctrl.relaunch()
					}
				})
			} else {
				ui.PrimaryButton(c.Key("settings-check-update"), "立即检查更新").Disabled(s.saving || snap.Checking || snap.Installing).OnClick(func() {
					s.updateNotice = ""
					if ctrl != nil {
						ctrl.checkManual()
					}
				})
			}
			ui.Button(c.Key("settings-open-releases"), "手动下载").Disabled(s.saving).OnClick(func() {
				if ctrl != nil {
					s.updateNotice = ctrl.openManualDownload(githubReleasesURL)
				}
			})
		})
		if s.updateNotice != "" {
			settingsNote(c, s.updateNotice)
		}
	})

	settingsCard(c, "update-policy", "自动检测策略", func() {
		ui.Checkbox(c.Key("auto-check-update"), &s.autoCheckUpdates, "启动时与定时自动检查更新（每 24 小时）").Disabled(s.saving)
		settingsNote(c, "在弹窗中选择「跳过此版本」会等到下个更高版本再提醒；选择「不提示」仅忽略本次运行期间的定时检测，下次重新打开软件时仍会提醒。")
		settingsNote(c, "如果自动下载失败，更新窗口会直接提供手动下载入口。")
	})

	if snap.SkippedVersion != "" {
		settingsCard(c, "update-skipped", "已跳过的版本", func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c.Key("settings-skipped-version"), "当前已跳过版本 "+formatVersionTag(snap.SkippedVersion)).Grow(1).MinWidth(0)
				ui.Button(c.Key("settings-clear-skipped"), "清除跳过记录").Disabled(s.saving).OnClick(func() {
					if ctrl != nil {
						ctrl.clearSkippedVersion()
					}
				})
			})
		})
	}
}

func (s *settings) isShortcutPage() bool {
	return strings.HasSuffix(s.page, "-keys")
}

func (s *settings) shortcutPage(c *ui.Context) {
	switch s.page {
	case pageAppKeys:
		settingsCard(c, "global", "全局快捷键", func() {
			s.shortcutRows(c, func(spec shortcutSpec) bool { return spec.scope == scopeGlobal })
		})
		settingsCard(c, "menu", "应用内快捷键", func() {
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
	case "confirm", "cancel", "copy", "save", "quick-save", "pin", "scroll", "understand", "recognize":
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
						s.recordShortcut(keyChord{mods: event.Mods, key: key, name: name}.formatDisplay())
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
	case pageGeneral:
		s.openAtLogin = false
		s.draft.RunAsAdmin = defaults.RunAsAdmin
		s.draft.PenBarrelErases = defaults.PenBarrelErases
	case pageCapture:
		s.draft.IncludeCursor, s.draft.ControlPick = defaults.IncludeCursor, defaults.ControlPick
	case pageBeautify:
		s.draft.Beautify = defaults.Beautify
	case pageToolbar:
		s.toolbarOrder = defaultToolbarOrder()
	case pageOutput:
		s.draft.SaveDir, s.draft.AutoSave = defaults.SaveDir, defaults.AutoSave
		s.draft.OutputFormat, s.draft.Filename = defaults.OutputFormat, defaults.Filename
	case pageOCR:
		s.draft.OCREngine, s.draft.ModelMirror = defaults.OCREngine, defaults.ModelMirror
		s.ocrChoice = ocrEngineChoiceLabel(defaults.OCREngine)
	case pagePrivacy:
		s.draft.Privacy = defaults.Privacy
	case pageHistory:
		s.draft.HistoryLimit, s.draft.FlatHistory = defaults.HistoryLimit, defaults.FlatHistory
		s.historyChoice = strconv.Itoa(defaults.HistoryLimit)
	case pagePalette:
		s.draft.CustomColors = defaults.CustomColors
	case pageUpdate:
		s.autoCheckUpdates = defaults.autoCheckUpdate()
		s.updateNotice = ""
	default:
		for _, spec := range shortcutSpecs {
			if spec.page == s.page {
				s.shortcutDraft[spec.id].value = formatShortcutDisplay(spec.initial)
			}
		}
	}
	s.err, s.recording = "", ""
}
