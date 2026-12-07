package app

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestBeautifyAddsMarginGradientAndShadow(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 200, 120))
	draw.Draw(source, source.Bounds(), image.NewUniform(color.RGBA{R: 250, G: 250, B: 250, A: 255}), image.Point{}, draw.Src)
	style := defaultBeautifyPrefs().resolve(2)
	if style == nil {
		t.Fatal("default beautify style is off")
	}
	styled, err := style.apply(source)
	if err != nil {
		t.Fatal(err)
	}
	padding := int(defaultBeautifyPrefs().Padding * 2)
	if styled.Bounds().Size() != image.Pt(200+2*padding, 120+2*padding) {
		t.Fatalf("styled size = %v", styled.Bounds().Size())
	}
	if got := styled.RGBAAt(padding+100, padding+60); got.R != 250 || got.G != 250 || got.B != 250 || got.A != 255 {
		t.Errorf("source pixels changed: %+v", got)
	}
	if got := styled.RGBAAt(0, 0); got.A != 255 || got == (color.RGBA{}) {
		t.Errorf("background corner = %+v", got)
	}
	plain := *style
	plain.shadow = false
	flat, err := plain.apply(source)
	if err != nil {
		t.Fatal(err)
	}
	at := image.Pt(styled.Bounds().Dx()/2, padding+120+20)
	withShadow, without := styled.RGBAAt(at.X, at.Y), flat.RGBAAt(at.X, at.Y)
	if withShadow.R >= without.R || withShadow.G >= without.G || withShadow.B >= without.B {
		t.Errorf("shadow did not darken the background: %+v vs %+v", withShadow, without)
	}
}

func TestBeautifyAppliesToCopyAndSaveJobsOnly(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 80, 40))
	draw.Draw(source, source.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	mark := annot{tool: toolRect, color: ui.RGB(255, 0, 0), width: 2, from: pt{X: 8, Y: 6}, to: pt{X: 40, Y: 30}}
	job := &renderJob{sel: box{W: 80, H: 40}, scale: 1, base: source, annots: []annot{mark}, beautify: defaultBeautifyPrefs().resolve(1)}
	raw, _ := job.output(false)
	if raw.Bounds().Size() != image.Pt(80, 40) {
		t.Fatalf("plain output = %v", raw.Bounds().Size())
	}
	styled, project := job.output(true)
	if styled.Bounds().Size() == raw.Bounds().Size() || project == nil || !project.beautified {
		t.Fatalf("beautified output = %v, project = %+v", styled.Bounds().Size(), project)
	}
	margin := float32(defaultBeautifyPrefs().resolve(1).margin())
	if len(project.marks) != 1 || project.marks[0].from.X != mark.from.X+margin || project.marks[0].to.Y != mark.to.Y+margin {
		t.Fatalf("marks did not move with the margin: %+v", project.marks)
	}
	if project.size.W != float32(styled.Bounds().Dx()) {
		t.Fatalf("project size = %+v for %v", project.size, styled.Bounds().Size())
	}
	data, err := project.encode()
	if err != nil || len(data) == 0 {
		t.Fatalf("beautified project was not saved: %v", err)
	}
	decoded, err := decodeProject(data)
	if err != nil || !decoded.beautified || len(decoded.marks) != 1 || decoded.marks[0].from != project.marks[0].from {
		t.Fatalf("reopened beautified project = %+v, %v", decoded, err)
	}
	if decoded.render().Bounds().Size() != styled.Bounds().Size() {
		t.Fatal("reopened project changed the framed size")
	}
	if again, _ := job.output(false); again.Bounds().Size() != raw.Bounds().Size() {
		t.Fatal("a plain output after a beautified one kept the margin")
	}
}

func TestBeautifyPrefsKeepConfiguredLookAcrossLegacyFlags(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("PINWELD_DATA_DIR", dir)
	if p := loadPrefs(); p.Beautify.Background == "" {
		t.Fatalf("fresh install prefs = %+v", p.Beautify)
	}
	path := filepath.Join(dir, "prefs.json")
	if err := os.WriteFile(path, []byte(`{"captureShortcut":"F4","pinShortcut":"F3"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if p := loadPrefs(); p.Beautify.Padding != defaultBeautifyPrefs().Padding {
		t.Fatalf("legacy prefs lost the default look: %+v", p.Beautify)
	}
	if err := os.WriteFile(path, []byte(`{"beautify":{"enabled":true,"padding":72,"radius":8,"shadow":true,"background":"sunrise"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p := loadPrefs()
	if p.Beautify.Padding != 72 || p.Beautify.Background != "sunrise" {
		t.Fatalf("stored beautify prefs = %+v", p.Beautify)
	}
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(); got.Beautify != p.Beautify {
		t.Fatalf("saved beautify prefs = %+v, want %+v", got.Beautify, p.Beautify)
	}
}

func TestBeautifyToolbarSwitchIsPerCapture(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 80, 40))
	draw.Draw(source, source.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	o := testOverlay(400, 300)
	o.sess.app = &app{prefs: defaultPrefs()}
	o.sess.project = flatProject(source, 1)
	o.sel, o.sess.hasSel = box{W: 80, H: 40}, true
	if job := o.sess.renderJob(); job == nil || job.beautify != nil {
		t.Fatalf("a fresh capture must start unbeautified: %+v", job)
	}

	var toggle tbItem
	for _, item := range o.layoutToolbar().items {
		if item.action == actBeautify {
			toggle = item
		}
	}
	if toggle.action != actBeautify || toggle.active || !toggle.enabled {
		t.Fatalf("missing initial beautify toggle: %+v", toggle)
	}
	o.act(toggle)
	if !o.sess.beautify {
		t.Fatal("toolbar did not enable beautification for this capture")
	}
	job := o.sess.renderJob()
	styled, project := job.output(true)
	if styled.Bounds().Size() == source.Bounds().Size() || project == nil || !project.beautified {
		t.Fatalf("enabled capture output was not beautified: %v, %+v", styled.Bounds().Size(), project)
	}
	for _, item := range o.layoutToolbar().items {
		if item.action == actBeautify {
			toggle = item
		}
	}
	if !toggle.active {
		t.Fatal("toolbar did not show the enabled state")
	}
	o.act(toggle)
	if o.sess.beautify || o.sess.renderJob().beautify != nil {
		t.Fatal("toolbar did not disable beautification for this capture")
	}
	if o.sess.app.prefs.Beautify != defaultPrefs().Beautify {
		t.Fatal("the capture switch changed the configured look")
	}
	next := testOverlay(400, 300)
	if next.sess.beautify {
		t.Fatal("the next capture inherited the previous switch")
	}

	entry, ok := toolbarEntryByID(tbiBeautify)
	if !ok || entry.label() != "截图美化" {
		t.Fatalf("toolbar settings label = %q, ok = %v", entry.label(), ok)
	}
	if entry.available(toolbarContext{whiteboard: true}) || entry.available(toolbarContext{pinned: true}) {
		t.Fatal("beautify toggle must not appear in whiteboard or pinned editor toolbars")
	}
	prefs := defaultPrefs()
	if got := (tbItem{action: actBeautify}).tooltip(&prefs); got != "开启截图美化" {
		t.Fatalf("inactive tooltip = %q", got)
	}
	if got := (tbItem{action: actBeautify, active: true}).tooltip(&prefs); got != "关闭截图美化" {
		t.Fatalf("active tooltip = %q", got)
	}
	o.sess.project.beautified = true
	o.sess.beautify = true
	if disabled := o.toolbarEntryItem(entry, false); disabled.enabled || disabled.active {
		t.Fatalf("already beautified project kept beautify toggle enabled: %+v", disabled)
	}
}

func TestBeautifyToolbarButtonPaintsIcon(t *testing.T) {
	o := testOverlay(40, 40)
	entry, ok := toolbarEntryByID(tbiBeautify)
	if !ok {
		t.Fatal("beautify toolbar item is missing")
	}
	item := o.toolbarEntryItem(entry, false)
	item.b = box{X: 6, Y: 6, W: tbButton, H: tbButton}
	o.tb = toolbarLayout{panel: box{W: 40, H: 40}, items: []tbItem{item}}
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(p *ui.Painter, r ui.Rect) {
			o.paintToolbar(p, r)
		})
	}, 40, 40, 1)
	ink := 0
	for y := item.b.Y; y < item.b.maxY(); y++ {
		for x := item.b.X; x < item.b.maxX(); x++ {
			if got := img.RGBAAt(int(x), int(y)); got.R > 100 && got.G > 100 && got.B > 100 {
				ink++
			}
		}
	}
	if ink == 0 {
		t.Fatal("the beautify toolbar button painted no icon")
	}
}

func TestBeautifyCustomColorFallback(t *testing.T) {
	b := normalizeBeautifyPrefs(beautifyPrefs{Padding: -4, Radius: 900, Background: beautifyBackgroundCustom, Color: "oops"})
	if b.Background != defaultBeautifyPrefs().Background || b.Color != "" || b.Padding != defaultBeautifyPrefs().Padding || b.Radius != defaultBeautifyPrefs().Radius {
		t.Fatalf("invalid custom background was kept: %+v", b)
	}
	b = normalizeBeautifyPrefs(beautifyPrefs{Padding: 52, Radius: 10, Background: beautifyBackgroundCustom, Color: "#FF8800"})
	from, to := b.colors()
	if from != to || from.R != 0xFF || from.G != 0x88 || from.B != 0x00 {
		t.Fatalf("custom colors = %+v, %+v", from, to)
	}
}

func TestBeautifySettingsPage(t *testing.T) {
	s := newSettings(&app{prefs: defaultPrefs()})
	tester := ui.NewTester(s.view, 760, 600)
	if err := tester.Click("截图美化"); err != nil {
		t.Fatal(err)
	}
	if s.page != pageBeautify || !tester.HasText("预览") || !tester.HasText("留白") || !tester.HasText("柔和阴影") {
		t.Fatalf("beautify page missing controls: %q", tester.Texts())
	}
	tester.SetSize(760, 1200)
	if err := tester.Click("晨曦"); err != nil {
		t.Fatal(err)
	}
	if s.draft.Beautify.Background != "sunrise" {
		t.Fatalf("picking a preset changed %+v", s.draft.Beautify)
	}
	s.draft.Beautify.Color = "invalid"
	if err := tester.Click("透明"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if s.draft.Beautify.Background != beautifyBackgroundTransparent {
		t.Fatalf("picking transparent background changed %+v", s.draft.Beautify)
	}
	if next, _, err := s.pending(); err != nil || next.Beautify.Background != beautifyBackgroundTransparent {
		t.Fatalf("pending transparent prefs = %+v, err = %v", next.Beautify, err)
	}
	if err := tester.Click("晨曦"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
}

func TestBeautifyTransparentBackground(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 200, 120))
	draw.Draw(source, source.Bounds(), image.NewUniform(color.RGBA{R: 250, G: 250, B: 250, A: 255}), image.Point{}, draw.Src)

	prefs := beautifyPrefs{Padding: 32, Radius: 12, Shadow: 45, Background: beautifyBackgroundTransparent}
	style := prefs.resolve(1)
	if style == nil || !style.transparent {
		t.Fatalf("transparent style = %+v", style)
	}
	margin := style.margin()
	mark := annot{tool: toolRect, color: ui.RGB(255, 0, 0), width: 2, from: pt{X: 12, Y: 12}, to: pt{X: 60, Y: 48}}
	job := &renderJob{sel: box{W: 200, H: 120}, scale: 1, base: source, annots: []annot{mark}, beautify: style}
	styled, project := job.output(true)
	if styled == nil || project == nil || !project.beautified {
		t.Fatalf("transparent output = %v, project = %+v", styled, project)
	}
	if got := styled.RGBAAt(0, 0); got != (color.RGBA{}) {
		t.Fatalf("outer corner should stay transparent, got %+v", got)
	}
	if got := styled.RGBAAt(margin+100, margin+60); got.R != 250 || got.G != 250 || got.B != 250 || got.A != 255 {
		t.Fatalf("center pixels changed: %+v", got)
	}
	if got := styled.RGBAAt(styled.Bounds().Dx()/2, margin+120+6); got.A == 0 || got.R != 0 || got.G != 0 || got.B != 0 {
		t.Fatalf("expected translucent black shadow under image, got %+v", got)
	}
	data, err := project.encode()
	if err != nil || len(data) == 0 {
		t.Fatalf("encode transparent project: %v", err)
	}
	decoded, err := decodeProject(data)
	if err != nil || !decoded.beautified || decoded.render().RGBAAt(0, 0) != (color.RGBA{}) {
		t.Fatalf("decode transparent project: %+v, %v", decoded, err)
	}

	shadowless := beautifyPrefs{Padding: 0, Radius: 12, Shadow: 0, Background: beautifyBackgroundTransparent}.resolve(1)
	clipped, err := shadowless.apply(source)
	if err != nil {
		t.Fatal(err)
	}
	if clipped.Bounds().Size() != source.Bounds().Size() || clipped.RGBAAt(0, 0).A != 0 || clipped.RGBAAt(100, 60).A != 255 {
		t.Fatalf("shadowless transparent clip = %v, corner = %+v, center = %+v", clipped.Bounds().Size(), clipped.RGBAAt(0, 0), clipped.RGBAAt(100, 60))
	}
}

func TestBeautifyBakesRedaction(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 120, 60))
	draw.Draw(source, source.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	mark := annot{tool: toolRedact, from: pt{X: 10, Y: 10}, to: pt{X: 60, Y: 40}}
	job := &renderJob{sel: box{W: 120, H: 60}, scale: 1, base: source, annots: []annot{mark}, beautify: defaultBeautifyPrefs().resolve(1)}
	_, project := job.output(true)
	if project == nil || !project.beautified || len(project.marks) != 0 {
		t.Fatalf("redacted beautified project = %+v", project)
	}
	if data, err := project.encode(); err != nil || len(data) != 0 {
		t.Fatalf("redacted frame should keep only its finished picture: %v, %d bytes", err, len(data))
	}
}

func TestBeautifyShadowLevel(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 120, 80))
	draw.Draw(source, source.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	style := func(level float64) *beautifyStyle {
		b := defaultBeautifyPrefs()
		b.Padding, b.Radius, b.Shadow = 32, 8, shadowLevel(level)
		return b.resolve(1)
	}
	if off := style(0); off == nil || off.shadow {
		t.Fatalf("level 0 still draws a shadow: %+v", off)
	}
	soft, hard := style(20), style(90)
	if !soft.shadow || !hard.shadow {
		t.Fatal("levels above 0 must draw a shadow")
	}
	if hard.opacity <= soft.opacity || hard.blur <= soft.blur || hard.margin() <= soft.margin() {
		t.Fatalf("higher levels must be deeper and wider: %+v vs %+v", soft, hard)
	}
	if usual := defaultBeautifyPrefs().resolve(1); usual.opacity < 0.2 || usual.opacity > 0.32 {
		t.Fatalf("default shadow looks different: %+v", usual)
	}
	// A softer shadow leaves a bigger margin around the picture.
	imageOf := func(s *beautifyStyle) *image.RGBA {
		img, err := s.apply(source)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	if imageOf(hard).Bounds() == imageOf(soft).Bounds() {
		t.Fatal("deeper shadows need more room around the picture")
	}
}

func TestBeautifyReadsLegacyShadowFlag(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("PINWELD_DATA_DIR", dir)
	path := filepath.Join(dir, "prefs.json")
	for _, test := range []struct {
		value string
		want  shadowLevel
	}{
		{`{"beautify":{"enabled":true,"padding":40,"radius":10,"background":"mist"}}`, defaultBeautifyPrefs().Shadow},
		{`{"beautify":{"enabled":true,"padding":40,"radius":10,"shadow":true,"background":"mist"}}`, defaultBeautifyPrefs().Shadow},
		{`{"beautify":{"enabled":true,"padding":40,"radius":10,"shadow":false,"background":"mist"}}`, 0},
		{`{"beautify":{"enabled":true,"padding":40,"radius":10,"shadow":72,"background":"mist"}}`, 72},
		{`{"beautify":{"enabled":true,"padding":40,"radius":10,"shadow":168,"background":"mist"}}`, defaultBeautifyPrefs().Shadow},
	} {
		if err := os.WriteFile(path, []byte(test.value), 0o600); err != nil {
			t.Fatal(err)
		}
		p := loadPrefs()
		if p.Beautify.Shadow != test.want || p.Beautify.Padding != 40 || p.Beautify.Background != "mist" {
			t.Errorf("%s: shadow = %v, want %v (prefs %+v)", test.value, p.Beautify.Shadow, test.want, p.Beautify)
		}
		if err := p.save(); err != nil {
			t.Fatal(err)
		}
		if got := loadPrefs(); got.Beautify != p.Beautify {
			t.Errorf("%s: saved level changed to %v", test.value, got.Beautify.Shadow)
		}
	}
}

func TestBeautifyShadowSliderUpdatesDraft(t *testing.T) {
	s := newSettings(&app{prefs: defaultPrefs()})
	s.page = pageBeautify
	tester := ui.NewTester(s.view, 760, 1200)
	slider, ok := tester.AccessByRole(ui.RoleSlider, "阴影")
	if !ok {
		t.Fatalf("no shadow slider among %q", tester.Texts())
	}
	tester.ClickAt(slider.Bounds.X+slider.Bounds.W/2, slider.Bounds.Y+slider.Bounds.H/2)
	level := float64(s.draft.Beautify.Shadow)
	if level < 40 || level > 60 {
		t.Fatalf("clicking the middle of the shadow slider = %v", level)
	}
	if !tester.HasText(fmt.Sprintf("%d%%", int(level))) {
		t.Fatalf("the level readout did not follow: %q", tester.Texts())
	}
	// Zero leaves the picture without a shadow at all.
	s.draft.Beautify.Shadow = 0
	tester.Frame()
	if !tester.HasText("0%") || defaultBeautifyPrefs().resolve(1) == nil {
		t.Fatal("a zero level is not shown or resolved")
	}
}

func TestBeautifyPreviewKeepsItsContentInside(t *testing.T) {
	// The stand-in window needs a little over a hundred points of height;
	// no padding may take that away, or its contents spill out of the card.
	const minCard float32 = 102
	for padding := float64(0); padding <= beautifyMaxPadding; padding += 2 {
		shown := beautifyPreviewPadding(padding)
		if card := beautifyPreviewHeight - 2*shown; card < minCard {
			t.Fatalf("padding %v leaves the card %v points, less than %v", padding, card, minCard)
		}
	}
	if beautifyPreviewPadding(0) <= 0 || beautifyPreviewPadding(48) <= beautifyPreviewPadding(24) {
		t.Fatal("the preview margin does not follow the padding")
	}
}
