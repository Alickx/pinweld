package app

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/ocr"
)

type pinRecognition struct {
	ready                  bool
	text, selected, detail string
	bounds                 mygo.Rectangle
	preview                ui.Handle
	regions                []ocr.Region
	clicked, highlighted   int
}

func (p *pin) recognize() {
	if p.win == nil || p.editing || p.crop != nil || p.editor != nil {
		return
	}
	if p.recognition != nil {
		p.endRecognition()
		return
	}
	win, img, language := p.win, p.img, p.app.ocrLanguage
	state := &pinRecognition{bounds: win.Bounds()}
	p.recognition = state
	win.Invalidate()
	go func() {
		result, err := ocr.Analyze(img, language, true)
		win.Update(func() {
			if p.win != win || p.recognition != state || p.img != img {
				return
			}
			if err != nil {
				p.endRecognition()
				p.app.notify("识别失败", err.Error())
				return
			}
			state.text, state.regions, state.ready = result.PlainText(), result.Regions, true
			var kinds []string
			for _, code := range result.Codes {
				kind := code.Kind
				if code.Value == "" {
					kind += "（无文本）"
				}
				kinds = append(kinds, kind)
			}
			state.detail = "选中文字后，可复制或从「拖出文字」拖到其他 App"
			if state.text == "" && len(kinds) == 0 {
				if ocr.BarcodeSupported() {
					state.detail = "没有识别到文字或条码"
				} else {
					state.detail = "没有识别到文字"
				}
			} else if len(kinds) > 0 {
				state.detail = fmt.Sprintf("%d 个条码：%s", len(kinds), strings.Join(kinds, "、"))
			}
			area := mygo.Screen.DisplayNearestPoint(mygo.Point{X: state.bounds.X, Y: state.bounds.Y}).WorkArea
			width := min(max(state.bounds.Width, 420), area.Width)
			height := min(max(state.bounds.Height+160, 380), area.Height)
			win.SetBounds(mygo.Rectangle{X: max(area.X, min(state.bounds.X, area.X+area.Width-width)),
				Y: max(area.Y, min(state.bounds.Y, area.Y+area.Height-height)), Width: width, Height: height})
			win.Focus()
		})
	}()
}

func (p *pin) endRecognition() {
	if p.recognition == nil {
		return
	}
	state := p.recognition
	p.recognition = nil
	if p.win != nil {
		if state.ready {
			p.win.SetBounds(state.bounds)
		}
		p.win.Invalidate()
	}
}

func (p *pin) recognitionView(c *ui.Context) {
	state := p.recognition
	ui.Column(c).Fill().Padding(10).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "本机识别").Bold().Grow(1)
			ui.Button(c.Key("ocr-close"), "关闭识别").OnClick(p.endRecognition)
		})
		size := p.img.Bounds().Size()
		ui.Box(c.Key("ocr-picture")).Grow(1).FillWidth().Bind(&state.preview).
			Label("点选图片中的文字").HandleInput(func(event ui.InputEvent) bool {
			if event.Kind != ui.InputPointerDown || event.Button != 0 {
				return false
			}
			bounds := state.preview.Bounds(c)
			area := fitOCRPreview(box{W: bounds.W, H: bounds.H}, size.X, size.Y)
			for index, region := range state.regions {
				if ocrRegionBox(area, region).grow(2).contains(pt{X: event.X, Y: event.Y}) {
					state.clicked, state.highlighted = index+1, index+1
					return true
				}
			}
			return false
		}).Draw(func(painter *ui.Painter, rect ui.Rect) {
			area := fitOCRPreview(box{X: rect.X, Y: rect.Y, W: rect.W, H: rect.H}, size.X, size.Y)
			painter.Image(p.bmp, area.rect(), ui.FillBox)
			if index := state.highlighted - 1; index >= 0 && index < len(state.regions) {
				frame := ocrRegionBox(area, state.regions[index]).grow(2).rect()
				painter.Fill(frame, ui.RGBA(10, 132, 255, .18), 3)
				painter.Stroke(frame, accent, 3, 1)
			}
		})
		if state.text != "" {
			field := ui.TextArea(c.Key("ocr-text"), &state.text).ReadOnly(true).Height(86).Label("可选择的识别文字")
			if index := state.clicked - 1; index >= 0 && index < len(state.regions) {
				state.clicked = 0
				value := state.regions[index].Text
				if value != "" {
					if offset := strings.Index(state.text, value); offset >= 0 {
						start := utf8.RuneCountInString(state.text[:offset])
						field.SetTextSelection(start, start+utf8.RuneCountInString(value)).Focus()
					}
				}
			}
			start, end := field.TextSelection()
			runes := []rune(state.text)
			start, end = min(max(start, 0), len(runes)), min(max(end, 0), len(runes))
			state.selected = ""
			if end > start {
				state.selected = string(runes[start:end])
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Button(c.Key("ocr-copy-text"), "复制文字").OnClick(func() {
					mygo.Clipboard.WriteText(state.copyText())
					go mygo.Clipboard.Flush()
				})
				ui.Button(c.Key("ocr-drag-text"), "拖出文字").Cursor(ui.CursorGrab).DragDataFrom(func() transfer.Data {
					return transfer.TextData(state.copyText())
				})
			})
		}
		ui.Text(c, state.detail).FontSize(11).TextColor(c.Theme().TextMuted)
		p.app.keys().onShortcut(c, "pin-close", p.endRecognition)
		p.app.keys().onShortcut(c, "pin-recognize", p.endRecognition)
	})
}

func fitOCRPreview(area box, width, height int) box {
	zoom := min(area.W/float32(width), area.H/float32(height))
	w, h := float32(width)*zoom, float32(height)*zoom
	center := area.center()
	return box{X: center.X - w/2, Y: center.Y - h/2, W: w, H: h}
}

func ocrRegionBox(area box, region ocr.Region) box {
	return box{X: area.X + area.W*region.X, Y: area.Y + area.H*region.Y, W: area.W * region.Width, H: area.H * region.Height}
}

func (r *pinRecognition) copyText() string {
	if r.selected != "" {
		return r.selected
	}
	return r.text
}
