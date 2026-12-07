package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type updateViewKind uint8

const (
	updateViewChecking updateViewKind = iota
	updateViewUpToDate
	updateViewAvailable
	updateViewDownloading
	updateViewInstalling
	updateViewRestarting
	updateViewError
)

// updateWindow displays the update check / release notes / download progress /
// manual GitHub download fallback dialog.
type updateWindow struct {
	ctrl *updateController
	win  *mygo.Window

	kind        updateViewKind
	release     *updateRelease
	version     string
	errTitle    string
	errDetail   string
	notice      string
	downloaded  int64
	total       int64
	allowManual bool
	notesMD     markdown.Options
}

func newUpdateWindow(ctrl *updateController) *updateWindow {
	w := &updateWindow{ctrl: ctrl}
	w.notesMD.Theme = &markdown.Theme{FontSize: 12}
	return w
}

func (c *updateController) ensureWindow() *updateWindow {
	if c.win != nil {
		return c.win
	}
	w := newUpdateWindow(c)
	c.win = w
	w.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "检查更新",
		Width:     520,
		Height:    380,
		MinWidth:  460,
		MinHeight: 300,
		Content:   ui.View(w.view),
	})
	w.win.OnClose(w.handleClose)
	w.win.OnClosed(func() {
		if c.win == w {
			c.win = nil
		}
		w.win = nil
	})
	return w
}

// canClose reports whether the update window may close. Closing is only blocked
// while signature verification and file replacement are actively running; once
// installation finishes (or fails), closing and App.Relaunch / App.Quit must
// never be prevented.
func (w *updateWindow) canClose() bool {
	if w == nil || w.kind != updateViewInstalling {
		return true
	}
	return w.ctrl == nil || !w.ctrl.isInstalling()
}

func (w *updateWindow) handleClose(e *mygo.CloseEvent) {
	if !w.canClose() {
		if e != nil {
			e.PreventDefault()
		}
		return
	}
	if w.kind == updateViewChecking || w.kind == updateViewDownloading {
		if w.ctrl != nil {
			w.ctrl.cancelActive()
		}
	}
}

func (w *updateWindow) show(focus bool) {
	if w == nil || w.win == nil {
		return
	}
	w.win.Show()
	if focus {
		w.win.Focus()
	}
	w.win.Invalidate()
}

func (c *updateController) focusWindow() {
	if c.win != nil {
		c.win.show(true)
	}
}

func (c *updateController) openCheckingWindow() {
	w := c.ensureWindow()
	w.kind = updateViewChecking
	w.errTitle, w.errDetail, w.notice = "", "", ""
	w.show(true)
}

func (c *updateController) openUpToDateWindow() {
	w := c.ensureWindow()
	w.kind = updateViewUpToDate
	w.release = nil
	w.version = c.currentVersion()
	w.errTitle, w.errDetail, w.notice = "", "", ""
	w.show(true)
}

func (c *updateController) openAvailableWindow(rel *updateRelease) {
	if rel == nil {
		return
	}
	w := c.ensureWindow()
	w.kind = updateViewAvailable
	w.release = rel
	w.version = rel.Version
	w.errTitle, w.errDetail, w.notice = "", "", ""
	w.downloaded, w.total = 0, 0
	w.show(true)
}

func (c *updateController) setWindowDownloading(rel *updateRelease, downloaded, total int64) {
	w := c.ensureWindow()
	w.kind = updateViewDownloading
	w.release = rel
	if rel != nil {
		w.version = rel.Version
	}
	w.downloaded = downloaded
	w.total = total
	w.notice = ""
	w.show(false)
}

func (c *updateController) setWindowInstalling(rel *updateRelease) {
	w := c.ensureWindow()
	w.kind = updateViewInstalling
	w.release = rel
	if rel != nil {
		w.version = rel.Version
	}
	w.notice = ""
	w.show(false)
}

func (c *updateController) setWindowRestarting(rel *updateRelease, version string) {
	if c.win == nil {
		return
	}
	w := c.win
	w.kind = updateViewRestarting
	if rel != nil {
		w.release = rel
		w.version = rel.Version
	} else if version != "" {
		w.version = normalizeVersion(version)
	}
	w.errTitle, w.errDetail, w.notice = "", "", ""
	w.show(false)
}

func (c *updateController) openErrorWindow(rel *updateRelease, title, detail string) {
	w := c.ensureWindow()
	w.kind = updateViewError
	w.release = rel
	if rel != nil {
		w.version = rel.Version
	} else {
		w.version = ""
	}
	w.errTitle = title
	w.errDetail = strings.TrimSpace(detail)
	w.notice = ""
	w.allowManual = true
	w.show(true)
}

func (w *updateWindow) closeWindow() {
	if w.win != nil {
		w.win.Close()
	}
}

func (w *updateWindow) manualDownloadURL() string {
	if w.release != nil && strings.TrimSpace(w.release.ReleaseURL) != "" {
		return w.release.ReleaseURL
	}
	return releasePageURL(w.version)
}

func (w *updateWindow) openGitHubRelease() {
	w.notice = w.ctrl.openManualDownload(w.manualDownloadURL())
	if w.win != nil {
		w.win.Invalidate()
	}
}

func (w *updateWindow) view(c *ui.Context) {
	theme := c.Theme()
	if c.Shortcut(0, ui.KeyEscape) && w.canClose() {
		if w.kind == updateViewChecking || w.kind == updateViewDownloading {
			if w.ctrl != nil {
				w.ctrl.cancelActive()
			}
		}
		w.closeWindow()
		return
	}

	ui.Column(c.Key("update-root")).Fill().Padding(22).Gap(12).Children(func() {
		switch w.kind {
		case updateViewChecking:
			w.viewChecking(c, theme)
		case updateViewUpToDate:
			w.viewUpToDate(c, theme)
		case updateViewAvailable:
			w.viewAvailable(c, theme)
		case updateViewDownloading:
			w.viewDownloading(c, theme)
		case updateViewInstalling:
			w.viewInstalling(c, theme)
		case updateViewRestarting:
			w.viewRestarting(c, theme)
		case updateViewError:
			w.viewError(c, theme)
		}
		if w.notice != "" {
			ui.Text(c.Key("update-notice"), w.notice).FontSize(12).TextColor(theme.TextMuted).Selectable()
		}
	})
}

func (w *updateWindow) viewChecking(c *ui.Context, theme *ui.Theme) {
	ui.Text(c, "正在检查更新…").FontSize(19).Bold()
	ui.Text(c, fmt.Sprintf("当前版本：%s，正在获取最新版本信息。", formatVersionTag(w.ctrl.currentVersion()))).
		FontSize(13).TextColor(theme.TextMuted)
	ui.Progress(c.Key("update-checking-bar"), -1)
	ui.Box(c).Grow(1)
	ui.Row(c).Gap(8).Children(func() {
		ui.Spacer(c)
		ui.Button(c.Key("update-cancel-check"), "取消").OnClick(func() {
			w.ctrl.cancelActive()
			w.closeWindow()
		})
	})
}

func (w *updateWindow) viewUpToDate(c *ui.Context, theme *ui.Theme) {
	ui.Text(c, "当前已是最新版本").FontSize(19).Bold()
	ui.Text(c, fmt.Sprintf("Pinweld %s 已是最新版本。", formatVersionTag(w.ctrl.currentVersion()))).
		FontSize(13).TextColor(theme.TextMuted)
	ui.Box(c).Grow(1)
	ui.Row(c).Gap(8).Children(func() {
		ui.Button(c.Key("update-open-releases"), "查看详情").OnClick(w.openGitHubRelease)
		ui.Spacer(c)
		ui.PrimaryButton(c.Key("update-ok"), "确定").OnClick(w.closeWindow)
	})
}

func (w *updateWindow) viewAvailable(c *ui.Context, theme *ui.Theme) {
	newTag := formatVersionTag(w.version)
	curTag := formatVersionTag(w.ctrl.currentVersion())
	ui.Text(c, fmt.Sprintf("发现新版本 %s", newTag)).FontSize(19).Bold()
	ui.Text(c, fmt.Sprintf("当前版本：%s → 最新版本：%s", curTag, newTag)).FontSize(12).TextColor(theme.TextMuted)

	notes := ""
	if w.release != nil {
		notes = strings.TrimSpace(w.release.Notes)
	}
	if notes == "" {
		notes = "该版本未附带更新说明。"
	}
	ui.Column(c.Key("update-notes-card")).Grow(1).MinHeight(0).Padding(12).Gap(6).Radius(8).
		Background(theme.Surface).Border(1, theme.Border).Children(func() {
		ui.Text(c, "更新内容").FontSize(12).Bold()
		ui.Scroll(c.Key("update-notes-scroll")).Grow(1).MinHeight(0).Children(func() {
			markdown.View(c.Key("update-notes-text"), notes, &w.notesMD)
		})
	})

	canInstall := w.release != nil && w.release.CanInstall && w.release.Install != nil
	if canInstall {
		ui.Text(c, "更新完成后将自动安装并重启；如自动下载失败，可改为手动下载。").
			FontSize(11).TextColor(theme.TextMuted)
	} else {
		ui.Text(c, "当前安装方式不支持应用内直接替换，请手动下载最新版本。").
			FontSize(11).TextColor(theme.TextMuted)
	}

	ui.Row(c.Key("update-actions")).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Button(c.Key("update-skip"), "跳过此版本").OnClick(func() {
			w.ctrl.skipVersion(w.version)
			w.closeWindow()
		})
		ui.Button(c.Key("update-ignore"), "不提示").OnClick(func() {
			w.ctrl.muteVersion(w.version)
			w.closeWindow()
		})
		ui.Spacer(c)
		if canInstall {
			ui.Button(c.Key("update-manual-link"), "手动下载").OnClick(w.openGitHubRelease)
			ui.PrimaryButton(c.Key("update-install"), "更新并重启").OnClick(func() {
				w.ctrl.install(w.release)
			})
		} else {
			ui.PrimaryButton(c.Key("update-manual-primary"), "手动下载").OnClick(w.openGitHubRelease)
		}
	})
}

func (w *updateWindow) viewDownloading(c *ui.Context, theme *ui.Theme) {
	ui.Text(c, fmt.Sprintf("正在更新至 %s", formatVersionTag(w.version))).FontSize(19).Bold()
	progressVal := -1.0
	detail := "正在下载更新包…"
	if w.total > 0 {
		progressVal = min(max(float64(w.downloaded)/float64(w.total), 0), 1)
		pct := int(progressVal * 100)
		detail = fmt.Sprintf("正在下载… %d%%（%s / %s）", pct, formatByteSize(w.downloaded), formatByteSize(w.total))
	} else if w.downloaded > 0 {
		detail = fmt.Sprintf("正在下载… 已下载 %s", formatByteSize(w.downloaded))
	}
	ui.Text(c.Key("update-download-detail"), detail).FontSize(13).TextColor(theme.TextMuted)
	ui.Progress(c.Key("update-download-bar"), progressVal)
	ui.Text(c, "如果长时间无进度，可取消后重试或手动下载。").FontSize(12).TextColor(theme.TextMuted)
	ui.Box(c).Grow(1)
	ui.Row(c).Gap(8).Children(func() {
		ui.Button(c.Key("update-downloading-manual"), "手动下载").OnClick(w.openGitHubRelease)
		ui.Spacer(c)
		ui.Button(c.Key("update-cancel-download"), "取消下载").OnClick(func() {
			w.ctrl.cancelActive()
		})
	})
}

func (w *updateWindow) viewInstalling(c *ui.Context, theme *ui.Theme) {
	ui.Text(c, fmt.Sprintf("正在安装 %s…", formatVersionTag(w.version))).FontSize(19).Bold()
	ui.Text(c, "正在校验数字签名并替换应用文件，请稍候，勿关闭窗口。").FontSize(13).TextColor(theme.TextMuted)
	ui.Progress(c.Key("update-installing-bar"), -1)
	ui.Box(c).Grow(1)
}

func (w *updateWindow) viewRestarting(c *ui.Context, theme *ui.Theme) {
	ui.Text(c, fmt.Sprintf("正在重启以完成 %s 更新…", formatVersionTag(w.version))).FontSize(19).Bold()
	ui.Text(c, "新版本已安装完成，正在自动重启 Pinweld。如未自动退出，可点击立即重启或手动重新打开。").
		FontSize(13).TextColor(theme.TextMuted)
	ui.Progress(c.Key("update-restarting-bar"), -1)
	ui.Box(c).Grow(1)
	ui.Row(c).Gap(8).Children(func() {
		ui.Spacer(c)
		ui.Button(c.Key("update-restarting-close"), "关闭").OnClick(w.closeWindow)
		ui.PrimaryButton(c.Key("update-restarting-now"), "立即重启").OnClick(func() {
			w.ctrl.relaunch()
		})
	})
}

func (w *updateWindow) viewError(c *ui.Context, theme *ui.Theme) {
	title := w.errTitle
	if title == "" {
		title = "自动更新失败"
	}
	ui.Text(c, title).FontSize(19).Bold()
	ui.Text(c, "自动更新未能完成（网络可能连接超时或访问受限），请手动下载最新版本安装包。").
		FontSize(13).TextColor(theme.TextMuted)
	if w.errDetail != "" {
		ui.Column(c.Key("update-error-card")).Grow(1).MinHeight(0).Padding(12).Gap(4).Radius(8).
			Background(theme.Surface).Border(1, theme.Border).Children(func() {
			ui.Text(c, "错误详情").FontSize(12).Bold()
			ui.Scroll(c.Key("update-error-scroll")).Grow(1).MinHeight(0).Children(func() {
				ui.Text(c.Key("update-error-detail"), w.errDetail).FontSize(12).TextColor(theme.Danger).Selectable()
			})
		})
	} else {
		ui.Box(c).Grow(1)
	}
	ui.Row(c.Key("update-error-actions")).Gap(8).Children(func() {
		ui.Button(c.Key("update-error-close"), "关闭").OnClick(w.closeWindow)
		ui.Spacer(c)
		ui.Button(c.Key("update-error-retry"), "重试").OnClick(func() {
			if w.release != nil && w.release.CanInstall && w.release.Install != nil {
				w.ctrl.install(w.release)
			} else {
				w.ctrl.checkManual()
			}
		})
		ui.PrimaryButton(c.Key("update-error-manual"), "手动下载").OnClick(w.openGitHubRelease)
	})
}

func formatByteSize(n int64) string {
	switch {
	case n >= 1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	case n >= 1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d B", n)
	}
}
