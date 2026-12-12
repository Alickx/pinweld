package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"pinweld/internal/history"
)

// remember records a successful output without keeping disk I/O on the UI
// thread. Exported images are immutable and can be shared with the worker.
func (a *app) rememberProject(img *image.RGBA, project *captureProject, action string) {
	a.rememberProjectEncoded(img, nil, project, action)
}

func (a *app) rememberProjectEncoded(img *image.RGBA, encodedPNG []byte, project *captureProject, action string) {
	store, limit, flat := a.historyStore, a.prefs.HistoryLimit, a.prefs.FlatHistory
	if store == nil || limit == 0 {
		return
	}
	a.historyJobs.Add(1)
	go func() {
		var data []byte
		var err error
		if !flat {
			data, err = project.encode()
		}
		if err == nil {
			_, err = store.AddProjectEncoded(img, encodedPNG, float64(project.scale), action, limit, data, project.beautified)
		}
		a.historyJobs.Done()
		mygo.RunOnMain(func() {
			if err != nil {
				a.notify("截图历史未保存", err.Error())
			}
			if h := a.history; h != nil && h.win != nil {
				h.reload()
			}
		})
	}()
}

type historyWindow struct {
	app   *app
	win   *mygo.Window
	store *history.Store

	entries       []history.Entry
	all           []history.Entry
	query, filter string
	thumbs        map[string]*ui.Bitmap
	selected      int
	list          ui.ListState
	img           *image.RGBA
	bmp           *ui.Bitmap
	longImageMode int
	png           []byte
	loadedID      string

	loading, previewLoading, busy, confirmClear bool
	loadVersion, previewVersion                 uint64
	err, status                                 string
}

func (a *app) onHistory(*mygo.MenuItem, *mygo.Window) { a.openHistory() }

func (a *app) openHistory() {
	if a.history != nil && a.history.win != nil {
		a.history.win.Show()
		a.history.win.Focus()
		return
	}
	h := &historyWindow{app: a, store: a.historyStore, selected: -1, filter: "全部"}
	a.history = h
	h.win = mygo.NewWindow(mygo.WindowOptions{
		Title: "截图历史", Width: 880, Height: 620, MinWidth: 720, MinHeight: 500,
		Content: ui.View(h.view),
	})
	h.win.OnClosed(func() {
		h.loadVersion++
		h.previewVersion++
		h.win = nil
		h.img, h.bmp, h.png, h.thumbs = nil, nil, nil, nil
		if a.history == h {
			a.history = nil
		}
		a.scheduleMemoryReclaim()
	})
	h.reload()
}

func (h *historyWindow) current() (history.Entry, bool) {
	if h.selected < 0 || h.selected >= len(h.entries) {
		return history.Entry{}, false
	}
	return h.entries[h.selected], true
}

func (h *historyWindow) ready() bool {
	e, ok := h.current()
	return ok && e.ID == h.loadedID && h.img != nil && !h.busy && !h.previewLoading
}

func (h *historyWindow) reload() {
	if h.win == nil || h.store == nil {
		if h.store == nil {
			h.err = "无法打开应用数据目录"
		}
		return
	}
	h.loading = true
	h.loadVersion++
	version, win, store := h.loadVersion, h.win, h.store
	existing := make(map[string]*ui.Bitmap, len(h.thumbs))
	for id, bmp := range h.thumbs {
		existing[id] = bmp
	}
	go func() {
		entries, err := store.List()
		thumbs := make(map[string]*ui.Bitmap, len(entries))
		if err == nil {
			for _, e := range entries {
				if cached, ok := existing[e.ID]; ok && cached != nil {
					thumbs[e.ID] = cached
					continue
				}
				if img, tErr := store.ReadThumbnail(e.ID); tErr == nil {
					thumbs[e.ID] = ui.NewBitmap(img)
				}
			}
		}
		win.Update(func() {
			if h.win != win || h.loadVersion != version {
				return
			}
			h.loading = false
			if err != nil {
				h.err = "读取历史失败：" + err.Error()
				return
			}
			h.all, h.thumbs = entries, thumbs
			h.applyFilter()
		})
	}()
}

func (h *historyWindow) applyFilter() {
	previous, _ := h.current()
	h.entries = filterHistory(h.all, h.query, h.filter)
	h.selected = -1
	for index, entry := range h.entries {
		if entry.ID == previous.ID {
			h.selected = index
			break
		}
	}
	if h.selected < 0 && len(h.entries) > 0 {
		h.selected = 0
	}
	h.loadPreview()
}

func historyActionLabel(action string) string {
	switch action {
	case "快捷浮层":
		return "悬浮预览"
	case "长截图":
		return "滚动长截图"
	default:
		return action
	}
}

func filterHistory(entries []history.Entry, query, filter string) []history.Entry {
	var result []history.Entry
	terms := strings.Fields(strings.ToLower(query))
	for _, entry := range entries {
		if filter == "收藏" && !entry.Favorite || (filter == "含原图" || filter == "有工程") && !entry.Project {
			continue
		}
		displayAction := historyActionLabel(entry.Action)
		haystack := strings.ToLower(fmt.Sprintf("%s %s %s %d×%d %dx%d", entry.Action, displayAction, entry.CreatedAt.Local().Format("2006-01-02 15:04:05"), entry.Width, entry.Height, entry.Width, entry.Height))
		match := true
		for _, term := range terms {
			match = match && strings.Contains(haystack, term)
		}
		if match {
			result = append(result, entry)
		}
	}
	return result
}

func (h *historyWindow) loadPreview() {
	h.previewVersion++
	e, ok := h.current()
	if !ok {
		h.img, h.bmp, h.png, h.loadedID = nil, nil, nil, ""
		h.previewLoading = false
		return
	}
	if e.ID == h.loadedID {
		h.previewLoading = false
		return
	}
	h.img, h.bmp, h.png, h.loadedID = nil, nil, nil, ""
	h.previewLoading = true
	if h.win == nil || h.store == nil {
		return
	}
	version, win, store := h.previewVersion, h.win, h.store
	go func() {
		data, _, err := store.Read(e.ID)
		var img *image.RGBA
		if err == nil {
			var decoded image.Image
			decoded, err = png.Decode(bytes.NewReader(data))
			if err == nil {
				img = toRGBA(decoded)
			}
		}
		win.Update(func() {
			if h.win != win || h.previewVersion != version {
				return
			}
			h.previewLoading = false
			if err != nil {
				h.err = "图片读取失败，可删除此条记录：" + err.Error()
				return
			}
			h.img, h.bmp, h.png, h.loadedID = img, ui.NewBitmap(img), data, e.ID
		})
	}()
}

func historyRowColors(theme *ui.Theme, row ui.ListRow) (ui.Color, ui.Color) {
	if row.Selected() {
		if row.Emphasized() {
			return theme.Accent, theme.AccentText
		}
		return theme.SurfacePressed, theme.Text
	}
	if row.Hovered() {
		return theme.SurfaceHover, theme.TextMuted
	}
	return theme.Surface, theme.TextMuted
}

func historyLabel(e history.Entry) string {
	return e.CreatedAt.Local().Format("01-02 15:04:05")
}

func (h *historyWindow) view(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Padding(18).Gap(12).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "截图历史").FontSize(22).Bold()
			var size int64
			for _, e := range h.all {
				size += e.Bytes
			}
			ui.Text(c, fmt.Sprintf("%d / %d 张 · %.1f MB", len(h.entries), len(h.all), float64(size)/(1<<20))).
				FontSize(12).TextColor(t.TextMuted).Grow(1)
			ui.Button(c.Key("history-refresh"), "刷新").Disabled(h.busy || h.loading).OnClick(func() {
				h.err, h.status = "", ""
				h.reload()
			})
			ui.Button(c.Key("history-clear"), "清空…").Disabled(h.busy || h.loading || len(h.all) == 0).
				OnClick(func() { h.confirmClear = true })
		})
		note := fmt.Sprintf("最近 %d 张，最多 256 MB；仅保存在本机。", h.app.prefs.HistoryLimit)
		if h.app.prefs.HistoryLimit == 0 {
			note = "已暂停记录新截图；已有图片仍可使用，可在设置中重新开启。"
		}
		ui.Text(c, note).FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Gap(10).Children(func() {
			ui.TextInput(c.Key("history-search"), &h.query).Placeholder("搜索日期、尺寸、来源").Grow(1).OnChange(h.applyFilter)
			ui.Select(c.Key("history-filter"), &h.filter, []string{"全部", "收藏", "含原图"}).Width(120).OnChange(h.applyFilter)
		})

		ui.Row(c).Grow(1).Gap(14).Children(func() {
			h.list.Key = func(i int) any { return h.entries[i].ID }
			h.list.Label = func(i int) string { return historyLabel(h.entries[i]) }
			h.list.Selected = &h.selected
			ui.List(c.Key("history-list"), &h.list, len(h.entries)).Width(250).FillHeight().
				Disabled(h.busy || h.loading).OnChange(func() {
				h.err, h.status = "", ""
				h.loadPreview()
			}).Rows(func(row ui.ListRow) {
				e := h.entries[row.Index]
				bg, muted := historyRowColors(t, row)
				ui.Row(row.Context).Padding(8).Gap(10).Background(bg).Radius(8).Children(func() {
					if bm := h.thumbs[e.ID]; bm != nil {
						ui.Image(row.Context, bm).Size(84, 60).Fit(ui.Contain)
					} else {
						ui.Box(row.Context).Size(84, 60).Background(t.Border).Radius(4)
					}
					ui.Column(row.Context).Grow(1).Gap(5).Justify(ui.Center).Children(func() {
						label := historyLabel(e)
						if e.Favorite {
							label = "★ " + label
						}
						ui.Text(row.Context, label).FontSize(13).Bold()
						ui.Text(row.Context, fmt.Sprintf("%d × %d px", e.Width, e.Height)).FontSize(12).TextColor(muted)
						ui.Text(row.Context, historyActionLabel(e.Action)).FontSize(11).TextColor(muted)
					})
				})
			})
			ui.Column(c).Grow(1).FillHeight().Gap(10).Children(func() {
				ui.Box(c).Grow(1).FillWidth().Background(t.Surface).Border(1, t.Border).Radius(10).
					Children(func() {
						if e, ok := h.current(); ok && h.bmp != nil && e.Action == "长截图" {
							longImageView(c, h.bmp, e.Scale, &h.longImageMode)
						} else if h.bmp != nil {
							ui.Image(c, h.bmp).Fill().Padding(12).Fit(ui.Contain).Label("截图预览")
						} else {
							message := "还没有截图。复制、保存或贴图后会自动记录。"
							if h.loading || h.previewLoading {
								message = "正在读取图片…"
							} else if len(h.entries) > 0 {
								message = "请选择一张截图"
							} else if len(h.all) > 0 {
								message = "没有匹配的截图"
							}
							ui.Column(c).Fill().Center().Padding(20).Children(func() {
								ui.Text(c, message).TextColor(t.TextMuted)
							})
						}
					})
				if e, ok := h.current(); ok {
					ui.Text(c, e.CreatedAt.Local().Format("2006-01-02 15:04:05")+fmt.Sprintf("  ·  %d × %d px  ·  %s", e.Width, e.Height, historyActionLabel(e.Action))).
						FontSize(12).TextColor(t.TextMuted)
				}
				ui.Row(c).Gap(8).Children(func() {
					ui.PrimaryButton(c.Key("history-copy"), "复制").Disabled(!h.ready()).OnClick(h.copy)
					ui.Button(c.Key("history-pin"), "贴图").Disabled(!h.ready()).OnClick(h.pin)
					ui.Button(c.Key("history-save"), "另存为…").Disabled(!h.ready()).OnClick(h.save)
					_, selected := h.current()
					ui.Button(c.Key("history-delete"), "删除").Disabled(!selected || h.busy || h.loading).OnClick(h.delete)
				})
				ui.Row(c).Gap(8).Children(func() {
					entry, selected := h.current()
					favorite := "收藏"
					if entry.Favorite {
						favorite = "取消收藏"
					}
					ui.Button(c.Key("history-favorite"), favorite).Disabled(!selected || h.busy || h.loading).OnClick(h.favorite)
					ui.Button(c.Key("history-edit"), "再编辑").Disabled(!h.ready()).OnClick(h.edit)
					ui.Button(c.Key("history-workbench"), "加入工作台").Disabled(!h.ready()).OnClick(func() { h.app.openWorkbench(h.img) })
					ui.Button(c.Key("history-understand"), "内容理解").Disabled(!h.ready()).OnClick(func() { h.app.openUnderstanding(h.img, nil) })
				})
			})
		})
		if h.confirmClear {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "清空全部历史图片？此操作无法撤销。").Grow(1).FontSize(12)
				ui.Button(c.Key("history-confirm-clear"), "确认清空").Disabled(h.busy).OnClick(h.clear)
				ui.Button(c, "取消").OnClick(func() { h.confirmClear = false })
			})
		}
		if h.err != "" {
			ui.Text(c, h.err).FontSize(12).TextColor(t.Danger)
		} else if h.status != "" {
			ui.Text(c, h.status).FontSize(12).TextColor(t.TextMuted)
		}
		h.app.bindWindowMenuShortcuts(c)
	})
}

func (h *historyWindow) copy() {
	if !h.ready() {
		return
	}
	if err := mygo.Clipboard.WriteImage(h.png); err != nil {
		h.err = "复制失败：" + err.Error()
		return
	}
	go mygo.Clipboard.Flush()
	h.err, h.status = "", "已复制到剪贴板"
}

func (h *historyWindow) pin() {
	h.openPinned(false)
}

func (h *historyWindow) edit() {
	h.openPinned(true)
}

func (h *historyWindow) openPinned(edit bool) {
	if !h.ready() {
		return
	}
	e, _ := h.current()
	at := mygo.Screen.CursorScreenPoint()
	open := func(img *image.RGBA, project *captureProject) {
		if project == nil && e.Beautified {
			// A framed capture without a stored annotation layer was already
			// beautified: its picture is finished, and copying it again must
			// not add another frame.
			project = flatProject(img, e.Scale)
			project.beautified = true
		}
		var pinned *pin
		if e.Action == "长截图" {
			pinned = h.app.pinLongImage(img, image.Pt(at.X, at.Y), project)
		} else {
			pinned = h.app.pinImage(img, image.Pt(at.X, at.Y), e.Scale, project, "")
		}
		if pinned == nil {
			h.err, h.status = "无法新建贴图，请查看贴图工作区。", ""
			return
		}
		if edit {
			pinned.beginAnnotations()
		}
		h.err, h.status = "", "已贴到桌面"
	}
	img, win, store := h.img, h.win, h.store
	if !e.Project {
		open(img, nil)
		return
	}
	h.busy = true
	go func() {
		data, err := store.ReadProject(e.ID)
		var project *captureProject
		if err == nil {
			project, err = decodeProject(data)
		}
		win.Update(func() {
			if h.win != win {
				return
			}
			h.busy = false
			if err != nil && edit {
				h.err = "无法恢复标注层：" + err.Error()
				return
			}
			open(img, project)
		})
	}()
}

func (h *historyWindow) favorite() {
	if entry, ok := h.current(); ok && h.store != nil {
		store := h.store
		h.mutate(func() error { return store.SetFavorite(entry.ID, !entry.Favorite) }, "已更新收藏")
	}
}

func (h *historyWindow) save() {
	if !h.ready() || h.win == nil {
		return
	}
	e, _ := h.current()
	img, out, win := h.img, h.app.localOutput(), h.win
	h.busy = true
	go func() {
		path, err := out.write(img, "历史截图", e.CreatedAt.Local(), false, win)
		win.Update(func() {
			if h.win != win {
				return
			}
			h.busy = false
			if err != nil {
				h.err = "保存失败：" + err.Error()
			} else if path != "" {
				h.err, h.status = "", "已保存："+path
			}
		})
	}()
}

func (h *historyWindow) mutate(work func() error, status string) {
	if h.busy || h.win == nil || h.store == nil {
		return
	}
	h.busy = true
	h.previewVersion++
	win := h.win
	go func() {
		err := work()
		win.Update(func() {
			if h.win != win {
				return
			}
			h.busy, h.confirmClear = false, false
			h.img, h.bmp, h.png, h.loadedID = nil, nil, nil, ""
			h.err, h.status = "", status
			if err != nil {
				h.err = "操作失败：" + err.Error()
			}
			h.reload()
		})
	}()
}

func (h *historyWindow) delete() {
	e, ok := h.current()
	if !ok || h.store == nil {
		return
	}
	store := h.store
	h.mutate(func() error { return store.Delete(e.ID) }, "已删除")
}

func (h *historyWindow) clear() {
	if h.store != nil {
		h.mutate(h.store.Clear, "已清空历史")
	}
}

// trimHistory is called on the UI thread after a retention setting changes.
func (a *app) trimHistory() {
	if a.historyStore == nil || a.prefs.HistoryLimit == 0 {
		return
	}
	store, limit := a.historyStore, a.prefs.HistoryLimit
	a.historyJobs.Add(1)
	go func() {
		err := store.Trim(limit)
		a.historyJobs.Done()
		mygo.RunOnMain(func() {
			if err != nil {
				a.notify("清理截图历史失败", err.Error())
			}
			if h := a.history; h != nil && h.win != nil {
				h.reload()
			}
		})
	}()
}
