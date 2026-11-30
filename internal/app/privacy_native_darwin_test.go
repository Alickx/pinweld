package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/ocr"
)

func TestVisionPrivacyMasksEmailWithinChineseLine(t *testing.T) {
	const prefix = "我的邮箱是 "
	const email = "qa-mask@example.invalid"
	const text = prefix + email + "，请查收"
	const width, height = 680, 150
	const x, y, size = 24, 48, 30
	var left, right float32
	fixture := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			p.Fill(r, ui.RGB(255, 255, 255), 0)
			p.Text(x, y, text, size, ui.RGB(0, 0, 0))
			prefixWidth, _ := p.MeasureText(0, ui.Span{Text: prefix, Size: size})
			endWidth, _ := p.MeasureText(0, ui.Span{Text: prefix + email, Size: size})
			left, right = x+prefixWidth, x+endWidth
		})
	}, width, height, 1)
	options := privacyPrefs{Email: true}
	var recognized []string
	result, err := ocr.AnalyzePrivacy(fixture, "", func(line string) []ocr.TextRange {
		recognized = append(recognized, line)
		return options.sensitiveRanges(line)
	}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	regions := options.redactRegions(result, box{W: width, H: height})
	if len(regions) != 1 || result.Regions[0].Text != email {
		var ink int
		for py := range height {
			for px := range width {
				if fixture.RGBAAt(px, py).R < 80 {
					ink++
				}
			}
		}
		t.Fatalf("matched regions: %+v, recognized lines: %q, measured range [%v, %v] and %d ink pixels", result.Regions, recognized, left, right, ink)
	}
	if mask := regions[0]; abs(mask.X-left) > 6 || abs(mask.maxX()-right) > 6 {
		t.Fatalf("email at [%v, %v], mask spans [%v, %v]", left, right, mask.X, mask.maxX())
	}
}
