package app

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPinContextMenuUsesContentUnderstanding(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 100, 70))
	pinned := &pin{img: photo, bmp: ui.NewBitmap(photo)}
	tester := ui.NewTester(pinned.view, 100, 70)
	tester.RightClickAt(50, 35)
	menu := tester.Menu()
	if !slices.Contains(menu, "图片内容理解…") || slices.Contains(menu, "识别文字") || slices.Contains(menu, "识别文字与条码") {
		t.Fatalf("pin recognition entries = %v", menu)
	}
}

func TestLegacyPinRecognitionShortcutIsRemoved(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MYGO_ENV", "development")
	t.Setenv("PINWELD_DATA_DIR", dir)
	data := []byte(`{"shortcuts":{"pin-recognize":"Alt+R","pin-save":"F8"}}`)
	if err := os.WriteFile(filepath.Join(dir, "prefs.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	keys := loadPrefs()
	if _, present := keys.Shortcuts["pin-recognize"]; present || keys.Shortcuts["pin-save"] != "F8" {
		t.Fatalf("loaded bindings = %v", keys.Shortcuts)
	}
	for _, mods := range []ui.Modifiers{ui.Cmd, ui.Alt} {
		if action := keys.shortcutAction(scopePin, ui.InputEvent{Key: ui.KeyR, Mods: mods}); action != "" {
			t.Errorf("removed pin binding still triggers %q with modifiers %v", action, mods)
		}
	}
	if action := keys.shortcutAction(scopeCapture, ui.InputEvent{Key: ui.KeyR, Mods: ui.Cmd}); action != "recognize" {
		t.Errorf("screenshot OCR shortcut triggers %q", action)
	}
}

func TestPinHoverOutline(t *testing.T) {
	const width, height, radius = 100, 70, 16
	photo := image.NewRGBA(image.Rect(0, 0, 1, 1))
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	photo.SetRGBA(0, 0, white)
	pinned := &pin{bmp: ui.NewBitmap(photo), hover: true}
	frame := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Draw(func(paint *ui.Painter, bounds ui.Rect) {
			paint.Clip(bounds, radius, func() { pinned.paint(paint, bounds, radius) })
		})
	}, width, height, 1)
	blue := func(pixel color.RGBA) bool { return pixel.B > 180 && int(pixel.B)-int(pixel.R) > 80 }
	for _, point := range []image.Point{{X: width / 2, Y: 0}, {X: 0, Y: height / 2}} {
		if pixel := frame.RGBAAt(point.X, point.Y); !blue(pixel) {
			t.Errorf("no highlight on the straight edge at %v: %v", point, pixel)
		}
	}
	arc := false
	for offset := 2; offset < radius; offset++ {
		if blue(frame.RGBAAt(offset, offset)) {
			arc = true
			break
		}
	}
	if !arc {
		t.Error("highlight is cut off at the rounded corner")
	}
	if pixel := frame.RGBAAt(width/2, height/2); pixel != white {
		t.Errorf("highlight changed the image center: %v", pixel)
	}
}

func TestPinContextMenuTogglesHighlight(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 1, 1))
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	photo.SetRGBA(0, 0, white)
	pinned := &pin{bmp: ui.NewBitmap(photo)}
	tester := ui.NewTester(pinned.view, 100, 70)
	tester.Move(50, 35)
	if got := tester.Image().RGBAAt(50, 0); got == white {
		t.Fatal("no highlight initially")
	}
	for _, hidden := range []bool{true, false} {
		tester.RightClickAt(50, 35)
		if err := tester.ChooseMenuItem("显示高亮边框"); err != nil {
			t.Fatal(err)
		}
		tester.Move(60, 35)
		if got := tester.Image().RGBAAt(50, 0); (got == white) != hidden {
			t.Fatalf("hide = %v but edge pixel is %v", hidden, got)
		}
	}
}

// TestPinTakesTheCopyCommand checks the edit command macOS sends for Cmd+C,
// which the Edit menu of the system takes before the pin window sees the key.
// The copy itself is the one the pin-copy shortcut makes: what matters here is
// that the command is taken rather than dropped.
func TestPinTakesTheCopyCommand(t *testing.T) {
	photo := image.NewRGBA(image.Rect(0, 0, 40, 30))
	pinned := &pin{img: photo, bmp: ui.NewBitmap(photo), editing: true}
	if !pinned.input(ui.InputEvent{Kind: ui.InputCommand, Text: "copy"}) {
		t.Fatal("the copy command of the Edit menu was dropped by the pin")
	}
	if pinned.input(ui.InputEvent{Kind: ui.InputCommand, Text: "paste"}) {
		t.Fatal("the pin took a paste command it has nothing to do with")
	}
}
