package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The update window shows the release notes as Markdown, not as its source.
func TestUpdateWindowRendersMarkdownNotes(t *testing.T) {
	ctrl := &updateController{}
	w := newUpdateWindow(ctrl)
	w.kind = updateViewAvailable
	w.version = "0.2.0"
	w.release = &updateRelease{
		Version: "0.2.0",
		Notes:   "### 新增\n\n- **自动更新**检测\n\n### 修复\n\n- 修复 `Windows` 截图",
	}

	tt := ui.NewTester(w.view, 520, 380)
	for _, want := range []string{"新增", "自动更新", "修复", "截图"} {
		if !tt.HasText(want) {
			t.Errorf("no %q in %q", want, tt.Texts())
		}
	}
	for _, raw := range []string{"###", "**", "`"} {
		if tt.HasText(raw) {
			t.Errorf("Markdown source %q shows: %q", raw, tt.Texts())
		}
	}
}
