package main

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
)

type capturePermissionGuide struct {
	win     *mygo.Window
	bundle  string
	opening bool
	err     string
}

// captureAppBundle identifies the bundle of the running executable without
// asking Launch Services to choose among copies by name or identifier.
func captureAppBundle(exe string) string {
	macOS := filepath.Dir(exe)
	contents := filepath.Dir(macOS)
	bundle := filepath.Dir(contents)
	if filepath.Base(macOS) == "MacOS" && filepath.Base(contents) == "Contents" && filepath.Ext(bundle) == ".app" {
		return bundle
	}
	return ""
}

func (a *app) askCapturePermission() {
	if guide := a.captureGuide; guide != nil {
		guide.win.Show()
		guide.win.Focus()
		return
	}
	exe, _ := os.Executable()
	guide := &capturePermissionGuide{bundle: captureAppBundle(exe)}
	a.captureGuide = guide
	guide.win = mygo.NewWindow(mygo.WindowOptions{
		Title: "屏幕录制权限", Width: 500, Height: 302, DisableResize: true,
		Content: ui.View(guide.view),
	})
	guide.win.OnClosed(func() { a.captureGuide = nil })
	guide.win.Focus()
}

func (guide *capturePermissionGuide) view(c *ui.Context) {
	theme := c.Theme()
	ui.Column(c).Fill().Padding(22).Gap(12).Children(func() {
		ui.Text(c, "允许录制屏幕以截图").FontSize(19).Bold()
		if guide.bundle == "" {
			ui.Text(c, "在「屏幕与系统音频录制」中允许启动本程序的终端，然后完全退出并重开终端。")
		} else {
			ui.Text(c, "在「屏幕与系统音频录制」中启用这份 App，再点「重新打开 App」。若未列出，用「＋」添加。")
			ui.Text(c, guide.bundle).FontSize(12).TextColor(theme.TextMuted).Selectable()
			ui.Text(c, "若已开启却仍需授权，请移除旧副本的条目，再添加当前副本。").FontSize(12).TextColor(theme.TextMuted)
		}
		if guide.err != "" {
			ui.Text(c, guide.err).FontSize(12)
		}
		ui.Box(c).Grow(1)
		ui.Row(c).Gap(8).Children(func() {
			ui.PrimaryButton(c.Key("capture-open-settings"), "打开系统设置").Disabled(guide.opening).OnClick(guide.openSettings)
			if guide.bundle != "" {
				ui.Button(c.Key("capture-relaunch"), "重新打开 App").OnClick(func() { mygo.App.Relaunch() })
			}
			ui.Button(c.Key("capture-later"), "稍后").OnClick(func() { guide.win.Close() })
		})
	})
}

func (guide *capturePermissionGuide) openSettings() {
	guide.opening, guide.err = true, ""
	win := guide.win
	go func() {
		err := permissionflow.OpenSettings(permissionflow.ScreenRecording)
		win.Update(func() {
			guide.opening = false
			if err != nil {
				guide.err = "无法打开系统设置，请手动进入「隐私与安全性」。"
			}
		})
	}()
}
