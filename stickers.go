package main

import "github.com/egoist/mygo/ui"

type stickerID int

var stickers = [...]struct {
	name  string
	glyph icon
}{
	{"对勾", iconCheck}, {"叉号", iconClose}, {"星标", iconStar}, {"爱心", iconHeart},
	{"警示", iconWarning}, {"标记", iconPin}, {"对话", iconBubble}, {"闪光", iconSparkles},
}

func (a annot) sticker() stickerID {
	id, _ := a.data.(stickerID)
	return id
}

func hitSticker(a annot, point pt, reach float32) bool { return boxBounds(a, reach/2).contains(point) }

func startSticker(s *session, mark *annot) { mark.data = s.sticker }

func finishSticker(_ *session, mark *annot) bool {
	if min(abs(mark.to.X-mark.from.X), abs(mark.to.Y-mark.from.Y)) < 4 {
		at := mark.from
		mark.from, mark.to = pt{X: at.X - 22, Y: at.Y - 22}, pt{X: at.X + 22, Y: at.Y + 22}
	}
	return true
}

func paintSticker(a annot, painter *ui.Painter, ox, oy float32) {
	frame := boxBetween(a.from, a.to).shifted(-ox, -oy)
	id := a.sticker()
	if !frame.empty() && id >= 0 && int(id) < len(stickers) {
		paintIconSized(painter, frame.rect(), stickers[id].glyph, a.color, min(frame.W, frame.H))
	}
}
