package main

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"snipaste/internal/history"
)

func TestHistoryViewSelectionAndEmptyLifecycle(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	entries := []history.Entry{
		{ID: "first", CreatedAt: time.Date(2026, 11, 26, 10, 0, 0, 0, time.Local), Width: 300, Height: 200, Action: "复制"},
		{ID: "second", CreatedAt: time.Date(2026, 11, 26, 9, 0, 0, 0, time.Local), Width: 300, Height: 200, Action: "保存"},
	}
	h := &historyWindow{app: &app{prefs: defaultPrefs()}, entries: entries, selected: 0, img: img, bmp: ui.NewBitmap(img), loadedID: "first"}
	tt := ui.NewTester(h.view, 880, 620)
	if button, ok := tt.AccessByRole(ui.RoleButton, "复制"); !ok || button.Bounds.Y < 500 {
		t.Errorf("preview did not fill remaining height: copy button at %+v", button.Bounds)
	}
	if !h.ready() || !tt.HasText("截图历史") {
		t.Fatal("history did not show a ready selection")
	}
	if err := tt.Click(historyLabel(entries[1])); err != nil {
		t.Fatal(err)
	}
	if h.selected != 1 || h.ready() || h.img != nil {
		t.Fatal("new selection kept the previous image actionable")
	}
	for range 3 {
		tt.Frame()
	}
	h.entries, h.selected, h.previewLoading = nil, -1, false
	tt.Frame()
	if !tt.HasText("还没有截图。复制、保存或贴图后会自动记录。") {
		t.Fatal("empty history has no guidance")
	}
	h.entries, h.selected = entries, 0
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	if h.selected != 1 {
		t.Error("history list lost keyboard selection after returning")
	}
	tt.SetSize(720, 500)
	tt.SetDark(true)
	tt.Frame()
}

func TestSelectionReleaseMatchesModifierPreview(t *testing.T) {
	for _, mods := range []ui.Modifiers{ui.Shift, ui.Alt, ui.Alt | ui.Shift} {
		o := testOverlay(800, 600)
		o.hasSel = false
		o.drag.start = pt{X: 200, Y: 200}
		o.ptr, o.mods, o.mode = pt{X: 310, Y: 250}, mods, modeDragSel
		o.sess.dragging(o)
		preview := o.sel
		o.sess.release(o)
		if o.sel != preview || !o.hasSel || o.mode != modeIdle {
			t.Errorf("modifiers %v: preview %+v, released %+v", mods, preview, o.sel)
		}
	}
}

func TestHistoryActionAlias(t *testing.T) {
	entry := history.Entry{
		ID:        "quick-1",
		CreatedAt: time.Date(2026, 11, 27, 10, 0, 0, 0, time.Local),
		Width:     320,
		Height:    200,
		Action:    "快捷浮层",
	}
	if got := historyActionLabel(entry.Action); got != "悬浮预览" {
		t.Fatalf("historyActionLabel(%q) = %q, want 悬浮预览", entry.Action, got)
	}
	if got := historyActionLabel("复制"); got != "复制" {
		t.Fatalf("historyActionLabel(复制) = %q, want 复制", got)
	}
	entries := []history.Entry{entry}
	for _, query := range []string{"悬浮预览", "快捷浮层"} {
		if got := filterHistory(entries, query, "全部"); len(got) != 1 || got[0].ID != entry.ID {
			t.Errorf("filterHistory(%q) = %+v, want %s", query, got, entry.ID)
		}
	}
}
