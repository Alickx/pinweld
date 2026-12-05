package app

import (
	"image"
	"image/color"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"pinweld/internal/ocr"
)

func TestPrivacyTextRangesMatchOnlyEnabledCategories(t *testing.T) {
	email := "Ａ＠ｅｘａｍｐｌｅ．ｏｒｇ"
	phone := "138" + " 0000 1234"
	bankCard := card("4" + "00000000000000")
	text := "🙂 我的邮箱是 " + email + "，电话 " + phone + " 42，卡号 " + bankCard + "。"
	for _, tc := range []struct {
		options privacyPrefs
		want    []string
	}{
		{privacyPrefs{Email: true}, []string{email}},
		{privacyPrefs{Phone: true}, []string{phone}},
		{privacyPrefs{Card: true}, []string{bankCard}},
		{privacyPrefs{ID: true}, nil},
		{defaultPrivacyPrefs(), []string{email, phone, bankCard}},
	} {
		var got []string
		for _, span := range tc.options.sensitiveRanges(text) {
			got = append(got, text[span.Start:span.End])
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%+v selected %q, want %q", tc.options, got, tc.want)
		}
	}
}

func TestPrivacyNumbersKeepAdjacentValuesSeparate(t *testing.T) {
	landline := "010-" + "55501000"
	shortLandline := "010-" + "5550111"
	mobile := "138" + " 0000 0000"
	international := "+44 20 " + "7946 0958"
	id := "110105" + "19491231" + "002X"
	bankCard := card("4242" + "77777777777")
	groupedCard := bankCard[:4] + " " + bankCard[4:8] + " " + bankCard[8:12] + " " + bankCard[12:]
	for _, tc := range []struct {
		name, text string
		options    privacyPrefs
		want       []string
	}{
		{"landline before one digit", "电话 " + landline + " 4", privacyPrefs{Phone: true}, []string{landline}},
		{"landline before two digits", "电话 " + landline + " 42", privacyPrefs{Phone: true}, []string{landline}},
		{"seven-digit landline before one digit", "电话 " + shortLandline + " 4", privacyPrefs{Phone: true}, []string{shortLandline}},
		{"mobile after date", "日期 2026-11-27 " + mobile, privacyPrefs{Phone: true}, []string{mobile}},
		{"international phone before two digits", "电话 " + international + " 42", privacyPrefs{Phone: true}, []string{international}},
		{"ID between numeric fields", "序号 42 " + id + " 8", privacyPrefs{ID: true}, []string{id}},
		{"card between numeric fields", "序号 42 " + bankCard + " 8", privacyPrefs{Card: true}, []string{bankCard}},
		// The leading 10 plus the first three groups also passes Luhn.
		{"grouped card after two digits", "序号 10 " + groupedCard, privacyPrefs{Card: true}, []string{groupedCard}},
		{"phone and card together", "号码 " + landline + " 42 " + bankCard, defaultPrivacyPrefs(), []string{landline, bankCard}},
		{"only card enabled", "号码 " + landline + " 42 " + bankCard, privacyPrefs{Card: true}, []string{bankCard}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, span := range tc.options.sensitiveRanges(tc.text) {
				got = append(got, tc.text[span.Start:span.End])
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("selected %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPrivacyRegionsRespectVisualCategories(t *testing.T) {
	result := ocr.Result{
		CodeRegions: []ocr.Region{{X: 0.1, Y: 0.2, Width: 0.1, Height: 0.1, Kind: "QR"}, {X: 0.5, Y: 0.2, Width: 0.3, Height: 0.1, Kind: "Code128"}},
		Faces:       []ocr.Region{{X: 0.5, Y: 0.6, Width: 0.2, Height: 0.2}},
	}
	selection := box{W: 400, H: 300}
	for _, tc := range []struct {
		options privacyPrefs
		at      pt
	}{
		{privacyPrefs{QR: true}, pt{X: 60, Y: 75}},
		{privacyPrefs{Barcode: true}, pt{X: 260, Y: 75}},
		{privacyPrefs{Face: true}, pt{X: 240, Y: 210}},
	} {
		regions := tc.options.redactRegions(result, selection)
		if len(regions) != 1 || !regions[0].contains(tc.at) {
			t.Errorf("%+v selected %v, want one region containing %v", tc.options, regions, tc.at)
		}
	}
}

func TestRedactedCaptureCanRemoveOneMask(t *testing.T) {
	o := testOverlay(800, 600)
	o.sel = box{X: 100, Y: 100, W: 400, H: 270}
	black := color.RGBA{A: 255}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	base := solidShot(image.Rect(0, 0, 400, 270), 1, white).Image
	o.annots.list = []annot{
		{tool: toolRedact, from: pt{X: 150, Y: 160}, to: pt{X: 240, Y: 190}},
		{tool: toolRedact, from: pt{X: 320, Y: 200}, to: pt{X: 400, Y: 230}},
	}
	tester := ui.NewTester(o.view, 800, 600)
	tester.ClickAt(170, 170)
	if o.annots.selected() != 0 {
		t.Fatal("click did not select the first mask")
	}
	if err := tester.Click("移除此处遮挡"); err != nil {
		t.Fatal(err)
	}
	job := &renderJob{sel: o.sel, base: base, scale: 1, annots: o.annots.list}
	img, project := job.output(false)
	if len(o.annots.list) != 1 || img.RGBAAt(70, 70) != white || img.RGBAAt(240, 110) != black || project.base != img {
		t.Fatal("removing one mask changed another mask or retained an editable project")
	}
	tester.Key(ui.Cmd, ui.KeyZ)
	if len(o.annots.list) != 2 || o.annots.selected() != 0 {
		t.Fatal("undo did not restore the selected mask")
	}
	tester.Key(0, ui.KeyDelete)
	if len(o.annots.list) != 1 || o.annots.list[0].from.X != 320 {
		t.Fatal("Delete did not remove only the selected mask")
	}
}
