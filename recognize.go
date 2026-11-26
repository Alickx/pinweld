package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"snipaste/internal/ocr"
)

// recognize reads the text in the selection with the system's Vision
// framework, puts it on the clipboard, and says how much there was. The
// capture stays open: the picture is still there to copy, save or pin.
func (s *session) recognize() {
	img := s.renderSelection()
	if img == nil {
		return
	}
	win := (*mygo.Window)(nil)
	if s.active != nil {
		win = s.active.win
	}
	s.flash("正在识别文字…")
	s.refresh(nil)
	go func() {
		text, err := ocr.Recognize(img)
		// The window may have gone while Vision read: the user copied and
		// the capture closed.
		if win == nil {
			return
		}
		win.Update(func() {
			switch {
			case errors.Is(err, ocr.ErrUnavailable):
				s.flash("这台系统没有可用的文字识别")
			case err != nil:
				s.flash("识别失败：" + err.Error())
			case strings.TrimSpace(text) == "":
				s.flash("没有识别到文字")
			default:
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
				s.flash(fmt.Sprintf("已复制 %d 行识别文字：%s", lines, first))
			}
			s.refresh(nil)
		})
	}()
}
