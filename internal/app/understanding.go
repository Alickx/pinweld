package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	"pinweld/internal/content"
	"pinweld/internal/contentnative"
	"pinweld/internal/fileutil"
	"pinweld/internal/ocr"
)

type understandingWindow struct {
	app                  *app
	win                  *mygo.Window
	ctx                  context.Context
	cancel               context.CancelFunc
	busy                 bool
	img                  *image.RGBA
	preview              *ui.Bitmap
	tab                  int
	status, language     string
	text, barcodes       string
	sheets               []understandingSheet
	sheet                string
	formula, latex       string
	from, to, translated string
	translationMessage   string
}

type understandingSheet struct {
	name, original, text string
	table                contentnative.Table
	styleLabel           string
	hasExcelChrome       bool
	stripped             bool
	rawTable             contentnative.Table
	strippedTable        contentnative.Table
	rawText              string
	strippedText         string
}

func (a *app) understandingItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "图片内容理解…", Click: func(*mygo.MenuItem, *mygo.Window) { a.openUnderstanding(nil, nil) }}
}

func (s *session) understand() {
	job := s.renderJob()
	if job == nil {
		return
	}
	if s.pinned == nil {
		s.close()
	}
	s.app.openUnderstanding(nil, job)
}

func (a *app) openUnderstanding(img *image.RGBA, job *renderJob) {
	window := a.understanding
	if window == nil {
		window = &understandingWindow{app: a, from: "English", to: "简体中文", language: ocrLanguages[0].name,
			status: "打开本地图片，或粘贴剪贴板中的图片。"}
		for _, language := range ocrLanguages {
			if a.ocrLanguage == language.tag {
				window.language = language.name
				break
			}
		}
		a.understanding = window
		window.win = mygo.NewWindow(mygo.WindowOptions{Title: "图片内容理解", Width: 880, Height: 580, MinWidth: 680, MinHeight: 480,
			Content: ui.View(window.view)})
		window.win.OnClose(func(*mygo.CloseEvent) {
			if window.cancel != nil {
				window.cancel()
			}
		})
		window.win.OnClosed(func() {
			window.win = nil
			a.understanding = nil
		})
	} else {
		window.win.Show()
	}
	window.win.Focus()
	if img != nil {
		window.analyze(func() (*image.RGBA, error) { return img, nil })
	} else if job != nil {
		window.analyze(func() (*image.RGBA, error) { return job.render(), nil })
	}
}

func (w *understandingWindow) analyze(load func() (*image.RGBA, error)) {
	if w.cancel != nil {
		w.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.ctx, w.cancel = ctx, cancel
	w.img, w.preview = nil, nil
	w.text, w.barcodes, w.formula, w.latex = "", "", "", ""
	w.sheets, w.sheet, w.tab = nil, "", 0
	w.translated, w.translationMessage = "", ""
	w.busy, w.status = true, "正在本地识别…"
	win, language := w.win, languageTag(w.language)
	win.Invalidate()
	go func() {
		img, err := load()
		var result content.Result
		var preview *ui.Bitmap
		if err == nil {
			result, err = content.Analyze(ctx, img, language)
			if img != nil && ctx.Err() == nil {
				preview = understandingPreview(img)
			}
		}
		win.Update(func() {
			if w.win != win || w.ctx != ctx || ctx.Err() != nil {
				return
			}
			w.busy = false
			w.img, w.preview = img, preview
			if err != nil {
				w.status = "识别失败：" + err.Error()
				return
			}
			w.applyResult(result)
		})
	}()
}

func understandingPreview(img *image.RGBA) *ui.Bitmap {
	size := img.Bounds().Size()
	const limit = 1280
	if side := max(size.X, size.Y); side > limit {
		thumb := image.NewRGBA(image.Rect(0, 0, max(1, size.X*limit/side), max(1, size.Y*limit/side)))
		draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = thumb
	}
	return ui.NewBitmap(img)
}

func (w *understandingWindow) applyResult(result content.Result) {
	w.text = result.DocumentText()
	w.formula = content.FormulaCandidates(result.OCR.Text)
	var codes []string
	for _, code := range result.OCR.Codes {
		value := code.Value
		if value == "" {
			value = "（无文本）"
		}
		codes = append(codes, code.Kind+"："+value)
	}
	w.barcodes = strings.Join(codes, "\n")
	styleLabel := ""
	var excelStripped *contentnative.Table
	if st := result.OCR.StructuredTable; st != nil {
		styleLabel = st.Style.String()
		if st.ExcelChrome {
			clean := st.StripExcelChrome()
			converted := content.TableFromStructured(clean)
			excelStripped = &converted
		}
	}
	for _, table := range result.Tables() {
		if text := content.TSV(table); text != "" {
			sheet := understandingSheet{
				name:       fmt.Sprintf("表格 %d", len(w.sheets)+1),
				original:   text,
				text:       text,
				table:      table,
				styleLabel: styleLabel,
				rawTable:   table,
				rawText:    text,
			}
			if len(w.sheets) == 0 && excelStripped != nil {
				if strippedText := content.TSV(*excelStripped); strippedText != "" && strippedText != text {
					sheet.hasExcelChrome = true
					sheet.stripped = true
					sheet.strippedTable = *excelStripped
					sheet.strippedText = strippedText
					sheet.table = *excelStripped
					sheet.original = strippedText
					sheet.text = strippedText
				}
			}
			w.sheets = append(w.sheets, sheet)
		}
	}
	if len(w.sheets) > 0 {
		w.sheet = w.sheets[0].name
		// Switch directly to the table tab when a strong structured table
		// (Excel, Feishu Bitable, or web admin table) was detected.
		if result.OCR.StructuredTable != nil && styleLabel != "" && styleLabel != "无边框表格" {
			w.tab = 1
		}
	}
	if w.text == "" && w.barcodes == "" {
		if ocr.BarcodeSupported() {
			w.status = "没有识别到文字或条码。"
		} else {
			w.status = "没有识别到文字。"
		}
		return
	}
	if ocr.BarcodeSupported() {
		w.status = fmt.Sprintf("识别完成 · %d 个条码 · %d 张表格", len(codes), len(w.sheets))
	} else {
		w.status = fmt.Sprintf("识别完成 · %d 张表格", len(w.sheets))
	}
	switch {
	case result.OCR.Engine == "onnx":
		w.status += " · 高精度离线识别"
	case result.LayoutAvailable:
		w.status += " · 版面分析"
	case len(w.sheets) != 0 && styleLabel != "":
		w.status += " · " + styleLabel + "结构已还原"
	case len(w.sheets) != 0:
		w.status += " · 表格位置由文字推断，请校对"
	}
}

func languageTag(name string) string {
	for _, language := range ocrLanguages {
		if language.name == name {
			return language.tag
		}
	}
	return ""
}

func (w *understandingWindow) paste() {
	if w.busy {
		return
	}
	w.analyze(func() (*image.RGBA, error) {
		data := mygo.Clipboard.ReadImage()
		if len(data) == 0 {
			return nil, errors.New("剪贴板没有图片")
		}
		return readImage(bytes.NewReader(data), imagePixelLimit)
	})
}

func (w *understandingWindow) choose() {
	if w.busy {
		return
	}
	win, ctx := w.win, w.ctx
	w.busy = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "打开本地图片", Filters: imageExtensions})
		win.Update(func() {
			if w.win != win || w.ctx != ctx {
				return
			}
			w.busy = false
			if err != nil {
				w.status = err.Error()
			} else if len(paths) != 0 {
				w.analyze(func() (*image.RGBA, error) { return readImageFile(paths[0], imagePixelLimit) })
			}
		})
	}()
}

func (w *understandingWindow) copy(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	mygo.Clipboard.WriteText(text)
	go mygo.Clipboard.Flush()
	w.status = "已复制到剪贴板。"
}

func (w *understandingWindow) translate() {
	if w.busy || w.ctx == nil {
		return
	}
	win, ctx, text, from, to := w.win, w.ctx, w.text, languageTag(w.from), languageTag(w.to)
	w.busy, w.translated, w.translationMessage = true, "", "正在本机翻译…"
	go func() {
		deadline, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()
		translated, err := content.Translate(deadline, text, from, to)
		win.Update(func() {
			if w.win != win || w.ctx != ctx {
				return
			}
			w.busy = false
			if errors.Is(err, context.DeadlineExceeded) {
				w.translationMessage = "系统翻译未响应，请确认语言包已下载后重试。"
			} else if err != nil {
				w.translationMessage = "翻译失败：" + err.Error()
			} else {
				w.translated, w.translationMessage = translated, "已完成本机翻译。"
			}
		})
	}()
}

func (w *understandingWindow) export(ext string, encode func() ([]byte, error)) {
	if w.busy || w.ctx == nil {
		return
	}
	win, ctx := w.win, w.ctx
	dir := w.app.saveDir()
	w.busy = true
	go func() {
		data, err := encode()
		var path string
		if err == nil && ctx.Err() == nil {
			path, err = contentSavePath(win, dir, ext)
			if err == nil && path != "" && ctx.Err() == nil {
				err = fileutil.WriteFile(path, data, 0o600)
			}
		}
		win.Update(func() {
			if w.win != win || w.ctx != ctx {
				return
			}
			w.busy = false
			if err != nil {
				w.status = "导出失败：" + err.Error()
			} else if path != "" {
				w.status = "已导出：" + path
			}
		})
	}()
}

func contentSaveDialog(win *mygo.Window, dir, ext string) (string, error) {
	return mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, Title: "导出识别结果",
		DefaultPath: filepath.Join(dir, "识别结果_"+time.Now().Format("2006-01-02_15-04-05")+"."+ext),
		Filters:     []mygo.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}}})
}

func (w *understandingWindow) view(c *ui.Context) {
	languages := make([]string, 0, len(ocrLanguages))
	for _, language := range ocrLanguages {
		languages = append(languages, language.name)
	}
	ui.Column(c).Fill().Padding(14).Gap(10).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Button(c.Key("understand-open"), "打开图片…").Disabled(w.busy).OnClick(w.choose)
			ui.Button(c.Key("understand-paste"), "粘贴图片").Disabled(w.busy).OnClick(w.paste)
			ui.Box(c).Grow(1)
			ui.Select(c.Key("understand-language"), &w.language, languages).Label("识别语言").Disabled(w.busy)
			ui.Button(c.Key("understand-engine"), "识别设置…").Disabled(w.busy).OnClick(func() {
				w.app.openSettingsOnPage(pageOCR)
			})
			ui.Button(c.Key("understand-reread"), "重新识别").Disabled(w.busy || w.img == nil).OnClick(func() {
				img := w.img
				w.analyze(func() (*image.RGBA, error) { return img, nil })
			})
			ui.Button(c.Key("understand-close"), "关闭").OnClick(func() { w.win.Close() })
		})
		ui.Row(c).Grow(1).FillWidth().Gap(14).Children(func() {
			ui.Box(c).Basis(0).Grow(2).FillHeight().Background(c.Theme().Surface).Radius(8).Draw(func(p *ui.Painter, rect ui.Rect) {
				if w.preview != nil && w.img != nil {
					size := w.img.Bounds().Size()
					p.Image(w.preview, fitOCRPreview(box{X: rect.X, Y: rect.Y, W: rect.W, H: rect.H}, size.X, size.Y).rect(), ui.FillBox)
				}
			})
			ui.Column(c).Basis(0).Grow(3).FillHeight().Gap(8).Children(func() {
				tabs := understandingTabs()
				if w.tab < 0 || w.tab >= len(tabs) {
					w.tab = 0
				}
				labels := make([]string, len(tabs))
				for i, tab := range tabs {
					labels[i] = tab.label
				}
				ui.Segmented(c.Key("understand-tabs"), &w.tab, labels...)
				switch tabs[w.tab].id {
				case "body":
					w.bodyView(c)
				case "table":
					w.tableView(c)
				case "formula":
					w.formulaView(c)
				case "translate":
					w.translationView(c, languages[1:])
				case "code":
					w.codeView(c)
				}
			})
		})
		ui.Text(c, w.status).FontSize(12).TextColor(c.Theme().TextMuted)
		w.app.keys().onShortcut(c, "dismiss-utility", func() { w.win.Close() })
		w.app.bindWindowMenuShortcuts(c)
	})
}

type understandingTab struct{ id, label string }

func understandingTabs() []understandingTab {
	tabs := []understandingTab{
		{id: "body", label: "正文"},
		{id: "table", label: "表格"},
		{id: "formula", label: "公式"},
	}
	if content.TranslateSupported() {
		tabs = append(tabs, understandingTab{id: "translate", label: "翻译"})
	}
	if ocr.BarcodeSupported() {
		tabs = append(tabs, understandingTab{id: "code", label: "条码"})
	}
	return tabs
}

func (w *understandingWindow) bodyView(c *ui.Context) {
	ui.Text(c, "校对正文后可复制或导出为可编辑的 Word 文档。").FontSize(12)
	ui.TextArea(c.Key("understand-body"), &w.text).Grow(1).FillWidth().Label("识别正文").ReadOnly(w.busy || w.img == nil)
	ui.Row(c).Gap(8).Children(func() {
		ui.Button(c.Key("understand-copy-text"), "复制正文").Disabled(strings.TrimSpace(w.text) == "").OnClick(func() { w.copy(w.text) })
		ui.Button(c.Key("understand-word"), "导出 Word…").Disabled(w.busy || strings.TrimSpace(w.text) == "").OnClick(func() {
			text := w.text
			w.export("docx", func() ([]byte, error) { return content.Word(text) })
		})
	})
}

func (w *understandingWindow) tableView(c *ui.Context) {
	if len(w.sheets) == 0 {
		ui.Text(c, "没有识别到可导出的表格。可单独框选表格后重新识别。").FontSize(12)
		return
	}
	var names []string
	var active *understandingSheet
	for index := range w.sheets {
		item := &w.sheets[index]
		names = append(names, item.name)
		if item.name == w.sheet {
			active = item
		}
	}
	ui.Select(c.Key("understand-sheet"), &w.sheet, names).Label("识别表格").Disabled(w.busy)
	if active == nil {
		return
	}
	if active.hasExcelChrome {
		label := "保留 Excel 行号列标"
		if !active.stripped {
			label = "去除 Excel 行号列标"
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "检测到 Excel 行号 / 列标（A/B/C、1/2/3）").FontSize(12).TextColor(c.Theme().TextMuted)
			ui.Button(c.Key("understand-excel-chrome"), label).Disabled(w.busy).OnClick(func() {
				active.stripped = !active.stripped
				if active.stripped {
					active.table, active.original, active.text = active.strippedTable, active.strippedText, active.strippedText
				} else {
					active.table, active.original, active.text = active.rawTable, active.rawText, active.rawText
				}
			})
		})
	}
	ui.Text(c, "各列用制表符分隔。复制表格会同时写入纯文本和表格格式，可直接粘贴到 Excel、飞书或 Word；修改后可导出为普通表格。").FontSize(12)
	ui.TextArea(c.Key("understand-table-"+active.name), &active.text).Grow(1).FillWidth().ReadOnly(w.busy).Label("表格文本")
	ui.Row(c).Gap(8).Children(func() {
		ui.Button(c.Key("understand-copy-table"), "复制表格").Disabled(strings.TrimSpace(active.text) == "").OnClick(func() {
			table := active.table
			if active.text != active.original {
				if parsed, err := content.ParseTSV(active.text); err == nil {
					table = parsed
				}
			}
			writeTableClipboard(active.text, table)
			w.status = "已复制表格，可直接粘贴到 Excel、飞书或 Word。"
		})
		ui.Button(c.Key("understand-copy-md"), "复制 Markdown").Disabled(strings.TrimSpace(active.text) == "").OnClick(func() {
			table := active.table
			if active.text != active.original {
				if parsed, err := content.ParseTSV(active.text); err == nil {
					table = parsed
				}
			}
			if md := content.Markdown(table); md != "" {
				w.copy(md)
				w.status = "已复制 Markdown 表格。"
			}
		})
		ui.Button(c.Key("understand-excel"), "导出 Excel…").Disabled(w.busy || strings.TrimSpace(active.text) == "").OnClick(func() {
			text, original, table := active.text, active.original, active.table
			w.export("xlsx", func() ([]byte, error) {
				if text != original {
					var err error
					table, err = content.ParseTSV(text)
					if err != nil {
						return nil, err
					}
				}
				return content.Excel(table)
			})
		})
	})
}

func (w *understandingWindow) formulaView(c *ui.Context) {
	ui.Text(c, "支持线性公式、上下标、根号及常用符号。不猜测二维排版，请校对原式。").FontSize(12)
	ui.TextArea(c.Key("understand-formula"), &w.formula).Grow(1).FillWidth().Label("可编辑的公式原文")
	ui.TextArea(c.Key("understand-latex-result"), &w.latex).Grow(1).FillWidth().Label("LaTeX 结果")
	ui.Row(c).Gap(8).Children(func() {
		ui.Button(c.Key("understand-latex"), "转换为 LaTeX").OnClick(func() {
			latex, err := content.LaTeX(w.formula)
			w.latex = latex
			if err != nil {
				w.status = err.Error()
			} else {
				w.status = "已转换，请对照原图校对 LaTeX。"
			}
		})
		ui.Button(c.Key("understand-copy-latex"), "复制 LaTeX").Disabled(w.latex == "").OnClick(func() { w.copy(w.latex) })
	})
}

func (w *understandingWindow) translationView(c *ui.Context, languages []string) {
	ui.Text(c, "翻译正文页的文字，仅使用系统已下载的语言包。").FontSize(12)
	ui.Row(c).Gap(8).Children(func() {
		ui.Select(c.Key("understand-from"), &w.from, languages).Label("源语言").Disabled(w.busy)
		ui.Text(c, "→")
		ui.Select(c.Key("understand-to"), &w.to, languages).Label("目标语言").Disabled(w.busy)
	})
	ui.TextArea(c.Key("understand-translation"), &w.translated).Grow(1).FillWidth().Label("翻译结果").ReadOnly(w.busy)
	if w.translationMessage != "" {
		ui.Text(c, w.translationMessage).FontSize(12).TextColor(c.Theme().TextMuted)
	}
	ui.Row(c).Gap(8).Children(func() {
		ui.Button(c.Key("understand-translate"), "本机翻译").Disabled(w.busy || strings.TrimSpace(w.text) == "").OnClick(w.translate)
		ui.Button(c.Key("understand-copy-translation"), "复制译文").Disabled(w.translated == "").OnClick(func() { w.copy(w.translated) })
	})
}

func (w *understandingWindow) codeView(c *ui.Context) {
	ui.Text(c, "只显示条码中的文本，不会打开链接。").FontSize(12)
	ui.TextArea(c.Key("understand-codes"), &w.barcodes).Grow(1).FillWidth().ReadOnly(true).Label("二维码与条码结果")
	ui.Button(c.Key("understand-copy-codes"), "复制条码结果").Disabled(w.barcodes == "").OnClick(func() { w.copy(w.barcodes) })
}
