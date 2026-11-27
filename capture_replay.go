package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"

	"github.com/egoist/mygo/ui"
	"snipaste/internal/history"
)

type captureReplay struct {
	host    *overlay
	entries []history.Entry
	entry   history.Entry
	index   int
	loading bool
	img     *image.RGBA
	bmp     *ui.Bitmap
}

func (s *session) stepReplay(o *overlay, older bool) {
	if s.app == nil || s.app.historyStore == nil || o.win == nil || s.mode != modeIdle {
		return
	}
	store := s.app.historyStore
	var entries []history.Entry
	index := 0
	if old := s.replay; old != nil {
		if !older && old.index == 0 {
			s.replay = nil
			s.refresh(nil)
			return
		}
		if old.loading {
			return
		}
		entries, index = old.entries, old.index
		if older {
			index++
		} else {
			index--
		}
		if index >= len(entries) {
			return
		}
	} else if !older {
		return
	}
	preview := &captureReplay{host: o, index: index, loading: true}
	s.replay = preview
	s.axPick = nil
	s.refresh(nil)
	win := o.win
	go func() {
		var err error
		if entries == nil {
			entries, err = store.List()
		}
		var img *image.RGBA
		var entry history.Entry
		if err == nil && len(entries) > 0 {
			var data []byte
			data, entry, err = store.Read(entries[index].ID)
			if err == nil {
				var decoded image.Image
				decoded, err = png.Decode(bytes.NewReader(data))
				if err == nil {
					img = toRGBA(decoded)
				}
			}
		}
		win.Update(func() {
			if s.replay != preview || o.win != win {
				return
			}
			if img == nil {
				s.replay = nil
				if err != nil {
					s.flash("读取截图历史失败：" + err.Error())
				} else {
					s.flash("还没有本地截图历史")
				}
			} else {
				preview.entries, preview.entry = entries, entry
				preview.img, preview.bmp, preview.loading = img, ui.NewBitmap(img), false
			}
			s.refresh(nil)
		})
	}()
}

func (r *captureReplay) displayBox() box {
	area := r.host.viewArea()
	size := r.img.Bounds().Size()
	area = area.inset(min(40, min(area.W, area.H)/8))
	scale := min(area.W/float32(size.X), area.H/float32(size.Y), 1/float32(r.entry.Scale))
	w, h := float32(size.X)*scale, float32(size.Y)*scale
	return box{X: area.center().X - w/2, Y: area.center().Y - h/2, W: w, H: h}
}

func (o *overlay) paintReplay(p *ui.Painter, replay *captureReplay) {
	p.Fill(o.area().rect(), ui.RGBA(0, 0, 0, 0.75), 0)
	if replay.host != o {
		return
	}
	label := "正在读取本地历史…"
	if replay.bmp != nil {
		p.Image(replay.bmp, o.toViewBox(replay.displayBox()).rect(), ui.FillBox)
		keys := o.sess.app.keys()
		label = fmt.Sprintf("历史 %d/%d · %s 更早  %s 更新  %s 返回  %s 复制  %s 保存  %s 贴图",
			replay.index+1, len(replay.entries), keys.keyHint("older"), keys.keyHint("newer"), keys.keyHint("cancel"),
			keys.keyHint("confirm"), keys.keyHint("save"), keys.keyHint("pin"))
	}
	o.paintPill(p, o.area(), label)
}
