package app

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type pinDesk struct {
	app             *app
	win             *mygo.Window
	group, target   string
	groupIndex      int
	groups, list    ui.ListState
	chosen          ui.Selection[string]
	form, name, err string
	removeGroup     bool
	removePins      []*pin
}

func (a *app) pinDeskItem() *mygo.MenuItem {
	return a.shortcutItem("show-pin-desk", "贴图工作区…", func(*mygo.MenuItem, *mygo.Window) { a.openPinDesk(nil) })
}

func (a *app) openPinDesk(selected *pin) {
	desk := a.pinSpace.desk
	if desk == nil {
		desk = &pinDesk{app: a}
		desk.resetGroup(a.pinSpace.active)
		a.pinSpace.desk = desk
		desk.win = mygo.NewWindow(mygo.WindowOptions{Title: "贴图工作区", Width: 800, Height: 560, MinWidth: 730, MinHeight: 460,
			Content: ui.View(desk.view)})
		desk.win.OnClosed(func() {
			desk.win = nil
			a.pinSpace.desk = nil
		})
	}
	if selected != nil && selected.group == a.pinSpace.active {
		desk.chosen.Clear()
		desk.chosen.Add(selected.id)
		desk.win.Invalidate()
	}
	desk.win.Show()
	desk.win.Focus()
}

func (d *pinDesk) resetGroup(group string) {
	d.group, d.target = group, ""
	d.groupIndex = slices.Index(d.app.pinSpace.groups, group)
	d.chosen.Clear()
	d.form, d.name, d.err, d.removeGroup, d.removePins = "", "", "", false, nil
	for _, name := range d.app.pinSpace.groups {
		if name != group {
			d.target = name
			break
		}
	}
}

func (d *pinDesk) switchGroup(group string) {
	space := &d.app.pinSpace
	if group == space.active || !slices.Contains(space.groups, group) {
		return
	}
	space.active = group
	for _, pinned := range d.app.pins {
		pinned.syncVisibility()
	}
	d.app.pinsChanged()
}

func (d *pinDesk) createOrRename() {
	space := &d.app.pinSpace
	name := strings.TrimSpace(d.name)
	if !validPinGroup(name) {
		d.err = "请输入 1–24 个字符的分组名称。"
		return
	}
	if d.form == "改名" && name == space.active {
		d.form, d.err = "", ""
		return
	}
	if hasPinGroup(space.groups, name) {
		d.err = "已有同名分组。"
		return
	}
	if d.form == "新建" && len(space.groups) < pinGroupLimit {
		space.groups = append(space.groups, name)
		d.switchGroup(name)
		return
	}
	if d.form != "改名" || space.active == defaultPinGroup {
		return
	}
	old := space.active
	space.groups[slices.Index(space.groups, old)] = name
	for _, pinned := range d.app.pins {
		if pinned.group == old {
			pinned.group = name
		}
	}
	space.active = name
	d.app.pinsChanged()
}

func (d *pinDesk) deleteGroup() {
	space := &d.app.pinSpace
	if space.active == defaultPinGroup {
		return
	}
	for _, pinned := range d.app.pins {
		if pinned.group == space.active {
			pinned.group = defaultPinGroup
		}
	}
	index := slices.Index(space.groups, space.active)
	space.groups = slices.Delete(space.groups, index, index+1)
	d.switchGroup(defaultPinGroup)
}

func (d *pinDesk) selected() []*pin {
	var result []*pin
	for _, pinned := range d.app.pins {
		if pinned.group == d.group && d.chosen.Has(pinned.id) {
			result = append(result, pinned)
		}
	}
	return result
}

func (d *pinDesk) applySelected(action func(*pin)) {
	for _, pinned := range d.selected() {
		action(pinned)
	}
}

func (d *pinDesk) moveSelected() {
	if d.target == d.group || !slices.Contains(d.app.pinSpace.groups, d.target) {
		return
	}
	d.applySelected(func(pinned *pin) {
		pinned.group = d.target
		pinned.syncVisibility()
	})
	d.chosen.Clear()
	d.app.pinsChanged()
}

func (d *pinDesk) view(c *ui.Context) {
	space, theme := &d.app.pinSpace, c.Theme()
	ui.Column(c).Fill().Padding(18).Gap(10).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "贴图工作区").FontSize(22).Bold()
			ui.Text(c, fmt.Sprintf("%d / %d 张 · 仅本机", len(d.app.pins), pinCountLimit)).FontSize(12).TextColor(theme.TextMuted).Grow(1)
			ui.Button(c.Key("pin-paste"), "从剪贴板贴图").Disabled(space.loading).OnClick(d.app.pasteAsPin)
		})
		selectHint := "桌面只显示当前分组。Ctrl 单击多选，Shift 选择范围；隐藏的贴图可在这里恢复。"
		if runtime.GOOS == "darwin" {
			selectHint = "桌面只显示当前分组。⌘ 单击多选，⇧ 选择范围；隐藏的贴图可在这里恢复。"
		}
		ui.Text(c, selectHint).FontSize(12).TextColor(theme.TextMuted)
		ui.Row(c).Grow(1).Gap(14).Children(func() {
			d.groupSidebar(c)
			d.pinList(c)
		})
		d.groupForm(c)
		if len(d.removePins) > 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("移除 %d 张贴图？不会删除截图历史。", len(d.removePins))).Grow(1)
				ui.Button(c.Key("pin-confirm-remove"), "确认移除").OnClick(func() {
					for _, pinned := range d.removePins {
						pinned.close()
					}
					d.removePins = nil
				})
				ui.Button(c.Key("pin-cancel-remove"), "取消").OnClick(func() { d.removePins = nil })
			})
		}
		if space.err != "" {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, space.err).FontSize(12).TextColor(theme.Danger).Grow(1)
				if space.store != nil && !space.readFailed {
					ui.Button(c.Key("pin-retry-save"), "重试保存").OnClick(d.app.savePins)
				}
			})
		}
		d.app.bindWindowMenuShortcuts(c)
	})
}

func (d *pinDesk) groupSidebar(c *ui.Context) {
	space, theme := &d.app.pinSpace, c.Theme()
	ui.Column(c).Width(192).FillHeight().Gap(8).Children(func() {
		ui.Text(c, "分组").Bold()
		d.groups.Key = func(index int) any { return space.groups[index] }
		d.groups.Label = func(index int) string { return space.groups[index] }
		d.groups.Selected = &d.groupIndex
		ui.List(c.Key("pin-groups"), &d.groups, len(space.groups)).FillWidth().Grow(1).Disabled(space.loading).
			OnChange(func() {
				if d.groupIndex >= 0 && d.groupIndex < len(space.groups) {
					d.switchGroup(space.groups[d.groupIndex])
				}
			}).Rows(func(row ui.ListRow) {
			name := space.groups[row.Index]
			count := 0
			for _, pinned := range d.app.pins {
				if pinned.group == name {
					count++
				}
			}
			bg, foreground := pinRowColors(theme, row)
			ui.Row(row.Context).FillWidth().Padding(8).Gap(6).Background(bg).Radius(6).Children(func() {
				ui.Text(row.Context, name).Grow(1).TextColor(foreground)
				ui.Text(row.Context, itoa(count)).FontSize(12).TextColor(foreground)
			})
		})
		ui.Row(c).Gap(6).Children(func() {
			ui.Button(c.Key("pin-group-add"), "新建").Disabled(space.loading || len(space.groups) >= pinGroupLimit).
				OnClick(func() { d.form, d.name, d.err, d.removeGroup, d.removePins = "新建", "", "", false, nil })
			ui.Button(c.Key("pin-group-rename"), "改名").Disabled(d.group == defaultPinGroup).
				OnClick(func() { d.form, d.name, d.err, d.removeGroup, d.removePins = "改名", d.group, "", false, nil })
			ui.Button(c.Key("pin-group-delete"), "删除").Disabled(d.group == defaultPinGroup).
				OnClick(func() { d.form, d.err, d.removeGroup, d.removePins = "", "", true, nil })
		})
	})
}

func (d *pinDesk) groupForm(c *ui.Context) {
	if d.form != "" {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, d.form+"分组")
			ui.TextInput(c.Key("pin-group-name"), &d.name).Placeholder("分组名称").Grow(1).OnSubmit(d.createOrRename)
			ui.PrimaryButton(c.Key("pin-group-save"), "确定").OnClick(d.createOrRename)
			ui.Button(c.Key("pin-group-cancel"), "取消").OnClick(func() { d.form, d.err = "", "" })
		})
	}
	if d.removeGroup {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "删除此分组？组内贴图将移入默认分组。").Grow(1)
			ui.Button(c.Key("pin-confirm-group-delete"), "确认删除").OnClick(d.deleteGroup)
			ui.Button(c.Key("pin-cancel-group-delete"), "取消").OnClick(func() { d.removeGroup = false })
		})
	}
	if d.err != "" {
		ui.Text(c, d.err).FontSize(12).TextColor(c.Theme().Danger)
	}
}

func (d *pinDesk) pinList(c *ui.Context) {
	var entries []*pin
	for _, pinned := range d.app.pins {
		if pinned.group == d.group {
			entries = append(entries, pinned)
		}
	}
	theme := c.Theme()
	ui.Column(c).Grow(1).FillHeight().Gap(8).Children(func() {
		ui.Text(c, fmt.Sprintf("%s · %d 张 · 已选 %d 张", d.group, len(entries), d.chosen.Len())).Bold()
		if len(entries) == 0 {
			ui.Column(c.Key("pin-empty")).Grow(1).FillWidth().Background(theme.Surface).Radius(8).Center().Padding(16).Children(func() {
				message := "本组暂无贴图。截图后贴图，或从剪贴板添加。"
				if d.app.pinSpace.loading {
					message = "正在恢复贴图工作区…"
				}
				ui.Text(c, message).TextColor(theme.TextMuted)
			})
		} else {
			d.list.Key = func(index int) any { return entries[index].id }
			d.list.Label = func(index int) string { return fmt.Sprintf("贴图 %d", index+1) }
			d.list.Selection = &d.chosen
			ui.List(c.Key("pin-list"), &d.list, len(entries)).FillWidth().Grow(1).Rows(func(row ui.ListRow) {
				pinned := entries[row.Index]
				bg, foreground := pinRowColors(theme, row)
				ui.Row(row.Context).FillWidth().Padding(8).Gap(10).Background(bg).Radius(8).Children(func() {
					if bmp := pinned.previewBitmap(); bmp != nil {
						ui.Image(row.Context, bmp).Size(84, 52).Fit(ui.Contain)
					} else {
						ui.Box(row.Context).Size(84, 52).Background(theme.Surface).Radius(4)
					}
					ui.Column(row.Context).Grow(1).Gap(3).Justify(ui.Center).Children(func() {
						kind := fmt.Sprintf("贴图 %d", row.Index+1)
						if pinned.text != "" {
							kind += " · 文字/色卡"
						}
						ui.Text(row.Context, kind).Bold().TextColor(foreground)
						ui.Text(row.Context, pinListDetail(pinned)).FontSize(12).TextColor(foreground)
					})
				})
			})
		}
		d.batchActions(c, entries)
	})
}

func pinRowColors(theme *ui.Theme, row ui.ListRow) (ui.Color, ui.Color) {
	if row.Selected() {
		if row.Emphasized() {
			return theme.Accent, theme.AccentText
		}
		return theme.SurfacePressed, theme.Text
	}
	if row.Hovered() {
		return theme.SurfaceHover, theme.Text
	}
	return theme.Surface, theme.Text
}

func pinListDetail(pinned *pin) string {
	size := pinned.pixelSize()
	status := "显示"
	if pinned.hidden {
		status = "已隐藏"
	}
	if pinned.passthrough {
		status += " · 穿透"
	}
	if pinned.transient {
		status += " · 仅本次"
	}
	return fmt.Sprintf("%d × %d px · %.0f%% · %s", size.X, size.Y, pinned.zoom*100, status)
}

func (d *pinDesk) batchActions(c *ui.Context, entries []*pin) {
	empty := d.chosen.Len() == 0
	ui.Row(c).Gap(6).Children(func() {
		ui.Button(c.Key("pin-select-all"), "全选").Disabled(len(entries) == 0).OnClick(func() {
			for _, pinned := range entries {
				d.chosen.Add(pinned.id)
			}
		})
		ui.PrimaryButton(c.Key("pin-show"), "显示").Disabled(empty).OnClick(func() { d.applySelected(func(pinned *pin) { pinned.setHidden(false) }) })
		ui.Button(c.Key("pin-hide"), "隐藏").Disabled(empty).OnClick(func() { d.applySelected(func(pinned *pin) { pinned.setHidden(true) }) })
		ui.Button(c.Key("pin-lock"), "穿透").Disabled(empty).OnClick(func() { d.applySelected(func(pinned *pin) { pinned.setPassthrough(true) }) })
		ui.Button(c.Key("pin-unlock"), "解锁").Disabled(empty).OnClick(func() { d.applySelected(func(pinned *pin) { pinned.setPassthrough(false) }) })
		ui.Button(c.Key("pin-remove"), "移除…").Disabled(empty).OnClick(func() {
			d.form, d.err, d.removeGroup, d.removePins = "", "", false, d.selected()
		})
	})
	ui.Row(c).Gap(6).Children(func() {
		var targets []string
		for _, name := range d.app.pinSpace.groups {
			if name != d.group {
				targets = append(targets, name)
			}
		}
		if len(targets) > 0 {
			ui.Select(c.Key("pin-target-group"), &d.target, targets).Width(148).Label("目标分组")
			ui.Button(c.Key("pin-move-group"), "移动到分组").Disabled(empty).OnClick(d.moveSelected)
		}
		ui.Button(c.Key("pin-session-only"), "仅本次").Disabled(empty).OnClick(func() { d.applySelected(func(pinned *pin) { pinned.setTransient(true) }) })
		ui.Button(c.Key("pin-keep"), "重启保留").Disabled(empty).OnClick(func() { d.applySelected(func(pinned *pin) { pinned.setTransient(false) }) })
	})
}
