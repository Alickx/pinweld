package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"pinweld/internal/content"
	"pinweld/internal/contentnative"
	"pinweld/internal/ocr"
)

// writeTableClipboard writes both plain-text TSV and HTML <table>
// representations to the system clipboard so pasting into Excel/Numbers,
// Feishu Docs, Word, or Notion keeps columns and merged cells intact across
// macOS and Windows.
func writeTableClipboard(tsv string, table contentnative.Table) {
	markup := content.HTMLTable(table)
	if markup == "" {
		mygo.Clipboard.WriteText(tsv)
		go mygo.Clipboard.Flush()
		return
	}
	data := transfer.New(transfer.NewItem(
		transfer.Bytes(transfer.Text, []byte(tsv)),
		transfer.Bytes(transfer.HTML, []byte(markup)),
	))
	if err := mygo.Clipboard.Write(data); err != nil {
		mygo.Clipboard.WriteText(tsv)
	}
	go mygo.Clipboard.Flush()
}

// recognize reads the text in the selection with the system's Vision
// framework, puts it on the clipboard, and says how much there was. The
// capture stays open: the picture is still there to copy, save or pin.
func (s *session) recognize() {
	job := s.renderJob()
	if job == nil || s.active == nil || s.active.win == nil {
		return
	}
	view, win := s.active, s.active.win
	language := s.app.ocrLanguage
	s.ocrSequence++
	sequence := s.ocrSequence
	if ocr.BarcodeSupported() {
		s.flash("正在识别文字与条码…")
	} else {
		s.flash("正在识别文字…")
	}
	s.refresh(nil)
	go func() {
		var result ocr.Result
		var err error
		if img := job.render(); img != nil {
			result, err = ocr.Analyze(img, language, true)
		}
		win.Update(func() {
			if view.win != win || sequence != s.ocrSequence {
				return
			}
			text := result.PlainText()
			switch {
			case errors.Is(err, ocr.ErrUnavailable):
				if !ocr.SystemSupported() {
					s.flash("当前系统无内置文字识别，请在设置 → 文字与表格识别下载离线识别")
				} else {
					s.flash("这台系统没有可用的文字识别")
				}
			case err != nil:
				s.flash("识别失败：" + err.Error())
			case strings.TrimSpace(text) == "":
				if len(result.Codes) > 0 {
					s.flash("检测到条码，但没有可复制的文本")
				} else if ocr.BarcodeSupported() {
					s.flash("没有识别到文字或条码")
				} else {
					s.flash("没有识别到文字")
				}
			default:
				if result.StructuredTable != nil && len(result.Codes) == 0 {
					st := *result.StructuredTable
					if st.ExcelChrome {
						st = st.StripExcelChrome()
					}
					table := content.TableFromStructured(st)
					tsv := st.TSV()
					if strings.TrimSpace(tsv) != "" {
						writeTableClipboard(tsv, table)
						kind := st.Style.String()
						if kind == "" {
							kind = "表格"
						}
						s.flash(fmt.Sprintf("已复制%s（%d 行 × %d 列）· 可直接粘贴到 Excel / 飞书 / Word", kind, st.Rows, st.Columns))
						break
					}
				}
				mygo.Clipboard.WriteText(text)
				go mygo.Clipboard.Flush()
				lines := strings.Count(text, "\n") + 1
				first := text
				if i := strings.IndexByte(first, '\n'); i >= 0 {
					first = first[:i]
				}
				if r := []rune(first); len(r) > 24 {
					first = string(r[:24]) + "…"
				}
				s.flash(fmt.Sprintf("已复制 %d 行 · %d 个条码：%s", lines, len(result.Codes), first))
			}
			s.refresh(nil)
		})
	}()
}

type ocrLanguage struct{ name, tag string }

var ocrLanguages = []ocrLanguage{{"自动检测", ""}, {"简体中文", "zh-Hans"}, {"繁體中文", "zh-Hant"},
	{"English", "en-US"}, {"日本語", "ja-JP"}, {"한국어", "ko-KR"}, {"Français", "fr-FR"}, {"Deutsch", "de-DE"}}

func (a *app) ocrLanguageItem() *mygo.MenuItem {
	var items []*mygo.MenuItem
	for _, language := range ocrLanguages {
		items = append(items, &mygo.MenuItem{Label: language.name, Click: func(*mygo.MenuItem, *mygo.Window) {
			a.ocrLanguage = language.tag
			a.notify("识别语言："+language.name, "使用系统文字识别，在本机完成。")
		}})
	}
	return &mygo.MenuItem{Label: "识别语言", Submenu: items}
}
