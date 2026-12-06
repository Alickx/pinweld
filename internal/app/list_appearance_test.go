package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestListRowColorsFollowFocus(t *testing.T) {
	type colors struct{ background, text ui.Color }
	for _, test := range []struct {
		name  string
		paint func(*ui.Theme, ui.ListRow) (ui.Color, ui.Color)
	}{
		{name: "pin", paint: pinRowColors},
		{name: "history", paint: historyRowColors},
	} {
		t.Run(test.name, func(t *testing.T) {
			selected, other := -1, ""
			list := ui.ListState{Selected: &selected}
			var theme *ui.Theme
			rows := make(map[int]colors)
			tt := ui.NewTester(func(c *ui.Context) {
				theme = c.Theme()
				rows = make(map[int]colors)
				ui.Column(c).Fill().Gap(8).Children(func() {
					ui.TextInput(c, &other).Label("其他输入")
					ui.List(c, &list, 2).Rows(func(row ui.ListRow) {
						bg, fg := test.paint(theme, row)
						rows[row.Index] = colors{bg, fg}
						ui.Text(row.Context, []string{"第一项", "第二项"}[row.Index])
					})
				})
			}, 320, 240)
			check := func(index int, want colors) {
				t.Helper()
				if got := rows[index]; got != want {
					t.Fatalf("row %d colors = %+v, want %+v", index, got, want)
				}
			}
			unselected := colors{theme.Surface, theme.Text}
			if test.name == "history" {
				unselected.text = theme.TextMuted
			}
			check(0, unselected)
			bounds, ok := tt.Find("第一项")
			if !ok {
				t.Fatal("first row not found")
			}
			tt.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
			hovered := colors{theme.SurfaceHover, theme.Text}
			if test.name == "history" {
				hovered.text = theme.TextMuted
			}
			check(0, hovered)
			if err := tt.Click("第二项"); err != nil {
				t.Fatal(err)
			}
			accent := colors{theme.Accent, theme.AccentText}
			check(1, accent)
			if err := tt.Click("其他输入"); err != nil {
				t.Fatal(err)
			}
			unfocused := colors{theme.SurfacePressed, theme.Text}
			check(1, unfocused)
			check(0, unselected)
			if err := tt.Click("第一项"); err != nil {
				t.Fatal(err)
			}
			check(0, accent)
			check(1, unselected)
			tt.SetDark(true)
			if err := tt.Click("其他输入"); err != nil {
				t.Fatal(err)
			}
			check(0, colors{theme.SurfacePressed, theme.Text})
			unselected = colors{theme.Surface, theme.Text}
			if test.name == "history" {
				unselected.text = theme.TextMuted
			}
			check(1, unselected)
		})
	}
}
