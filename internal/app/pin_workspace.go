package app

import (
	"crypto/rand"
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const pinTextSaveLimit = 16 << 10

type pinWorkspace struct {
	groups                        []string
	active                        string
	store                         *pinStore
	desk                          *pinDesk
	loading, readFailed, quitting bool
	err                           string
	timer                         *time.Timer
	change                        uint64
}

func newPinWorkspace() pinWorkspace {
	return pinWorkspace{groups: []string{defaultPinGroup}, active: defaultPinGroup}
}

func (a *app) loadPinWorkspace(dir string) {
	space := &a.pinSpace
	if dir == "" {
		space.err = "无法打开应用数据目录；贴图只保留到本次退出。"
		return
	}
	store := &pinStore{dir: filepath.Join(dir, "pin-workspace")}
	space.store, space.loading = store, true
	go func() {
		index, pins, err := store.loadWorkspace()
		mygo.RunOnMain(func() {
			if space.quitting {
				return
			}
			space.loading = false
			if err != nil {
				space.readFailed = true
				space.err = "读取贴图工作区失败；原文件未覆盖。" + err.Error()
				log.Println("pin workspace:", err)
				a.notify("无法恢复贴图工作区", "原文件已保留，可在贴图工作区查看详情。")
			} else {
				space.groups, space.active = index.Groups, index.Active
				for _, item := range pins {
					pinned := a.newPin(item.record, item.source, item.image, nil)
					pinned.size = item.size
					if pinned.img != nil {
						display := mygo.Screen.DisplayNearestPoint(mygo.Point{X: item.record.X, Y: item.record.Y})
						pinned.openWindow(display.ScaleFactor, true)
						pinned.syncVisibility()
					} else {
						pinned.deferred = true
					}
				}
			}
			a.refreshPinDesk()
		})
	}()
}

func (a *app) refreshPinDesk() {
	if desk := a.pinSpace.desk; desk != nil {
		if desk.group != a.pinSpace.active {
			desk.resetGroup(a.pinSpace.active)
		}
		if desk.win != nil {
			desk.win.Invalidate()
		}
	}
}

func (a *app) pinsChanged() {
	a.refreshPinDesk()
	space := &a.pinSpace
	if space.store == nil || space.loading || space.readFailed || space.quitting {
		return
	}
	space.change++
	change := space.change
	if space.timer != nil {
		space.timer.Stop()
	}
	space.timer = time.AfterFunc(220*time.Millisecond, func() {
		mygo.RunOnMain(func() {
			if space.change == change && space.timer != nil && !space.quitting {
				space.timer = nil
				a.savePins()
			}
		})
	})
}

func (a *app) savePins() {
	space := &a.pinSpace
	store := space.store
	if store == nil || space.loading || space.readFailed {
		return
	}
	index := pinIndex{Version: 1, Active: space.active, Groups: slices.Clone(space.groups)}
	sources := make(map[string]*image.RGBA, len(a.pins))
	for _, pinned := range a.pins {
		if pinned.transient {
			continue
		}
		record := pinned.record()
		index.Pins = append(index.Pins, record)
		sources[record.Asset] = pinned.source
	}
	version := store.version.Add(1)
	a.historyJobs.Add(1)
	go func() {
		store.mu.Lock()
		current := store.version.Load() == version
		var err error
		if current {
			err = store.save(index, sources)
		}
		store.mu.Unlock()
		a.historyJobs.Done()
		if !current {
			return
		}
		if err != nil {
			log.Println("pin workspace save:", err)
		}
		mygo.RunOnMain(func() {
			if space.quitting || store.version.Load() != version {
				return
			}
			if err != nil {
				if space.err == "" {
					a.notify("贴图工作区未保存", "可从工作区重试。")
				}
				space.err = "贴图工作区未保存：" + err.Error()
			} else {
				space.err = ""
			}
			a.refreshPinDesk()
		})
	}()
}

func (a *app) quitPinWorkspace() {
	space := &a.pinSpace
	space.quitting = true
	if space.timer != nil {
		space.timer.Stop()
		space.timer = nil
	}
	if space.change != 0 {
		a.savePins()
	}
}

func (a *app) resumePinWorkspace() {
	a.pinSpace.quitting = false
	for _, pinned := range a.pins {
		if pinned.win == nil && pinned.img != nil {
			display := mygo.Screen.DisplayNearestPoint(mygo.Point{X: pinned.at.X, Y: pinned.at.Y})
			pinned.openWindow(display.ScaleFactor, false)
		}
		pinned.syncVisibility()
	}
	a.refreshPinDesk()
}

func (a *app) canAddPin(img *image.RGBA) bool {
	if a.pinSpace.loading || a.pinSpace.quitting {
		a.notify("暂时无法贴图", "请等待工作区恢复后重试。")
		return false
	}
	size := img.Bounds().Size()
	remaining := pinPixelLimit
	for _, pinned := range a.pins {
		sz := pinned.pixelSize()
		remaining -= sz.X * sz.Y
	}
	if len(a.pins) >= pinCountLimit || size.X > min(remaining, imagePixelLimit)/size.Y {
		a.notify("贴图工作区已满", fmt.Sprintf("最多 %d 张、合计 %d 万像素。请移除部分贴图后重试。", pinCountLimit, pinPixelLimit/10000))
		return false
	}
	return true
}

func (a *app) newPin(record pinRecord, source, img *image.RGBA, project *captureProject) *pin {
	sz := image.Pt(record.Width, record.Height)
	if img != nil {
		sz = img.Bounds().Size()
	} else if source != nil {
		sz = source.Bounds().Size()
	}
	pinned := &pin{app: a, id: record.ID, asset: record.Asset, group: record.Group, at: image.Pt(record.X, record.Y),
		size: sz, source: source, img: img, zoom: record.Zoom, opacity: record.Opacity, text: record.Text, project: project,
		hidden: record.Hidden, onTop: record.OnTop, passthrough: record.Passthrough, noHighlight: record.NoHighlight,
		gray: record.Gray, inverted: record.Inverted, transient: len(record.Text) > pinTextSaveLimit}
	a.pins = append(a.pins, pinned)
	return pinned
}

func (p *pin) record() pinRecord {
	at := p.at
	if p.editor != nil {
		at = image.Pt(p.savedBounds.X, p.savedBounds.Y)
	} else if p.win != nil {
		bounds := p.win.Bounds()
		at = image.Pt(bounds.X, bounds.Y)
	}
	sz := p.pixelSize()
	return pinRecord{ID: p.id, Asset: p.asset, Group: p.group, X: at.X, Y: at.Y, Width: sz.X, Height: sz.Y, Zoom: p.zoom, Opacity: p.opacity,
		Hidden: p.hidden, OnTop: p.onTop, NoHighlight: p.noHighlight, Passthrough: p.passthrough,
		Gray: p.gray, Inverted: p.inverted, Text: p.text}
}

func (p *pin) updateAsset() {
	p.asset = rand.Text()
	p.app.pinsChanged()
}

// loadDeferred decodes a lazily-loaded pin from disk when it becomes visible.
func (p *pin) loadDeferred() {
	if p.img != nil || p.loading || p.app == nil || p.app.pinSpace.store == nil {
		return
	}
	p.loading = true
	path := p.app.pinSpace.store.assetPath(p.asset)
	gray, inverted := p.gray, p.inverted
	go func() {
		source, err := readPinAsset(path, imagePixelLimit)
		mygo.RunOnMain(func() {
			p.loading = false
			if err != nil || !slices.Contains(p.app.pins, p) || p.app.pinSpace.quitting {
				return
			}
			p.source = source
			p.img = filterPin(source, gray, inverted)
			p.size = p.img.Bounds().Size()
			p.deferred = false
			p.thumb = nil
			if p.win == nil {
				display := mygo.Screen.DisplayNearestPoint(mygo.Point{X: p.at.X, Y: p.at.Y})
				p.openWindow(display.ScaleFactor, true)
			}
			p.syncVisibility()
			p.app.refreshPinDesk()
		})
	}()
}

// previewBitmap returns the bitmap shown in pinDesk rows: the full bitmap when
// loaded, or a small lazily-decoded thumbnail for unloaded hidden/inactive pins.
func (p *pin) previewBitmap() *ui.Bitmap {
	if p.bmp != nil {
		return p.bmp
	}
	if p.thumb != nil {
		return p.thumb
	}
	if p.thumbLoading || p.app == nil || p.app.pinSpace.store == nil {
		return nil
	}
	p.thumbLoading = true
	path := p.app.pinSpace.store.assetPath(p.asset)
	go func() {
		raw, err := os.ReadFile(path)
		var thumb *ui.Bitmap
		if err == nil {
			thumb, err = ui.DecodeBitmapScaled(raw, 168)
		}
		mygo.RunOnMain(func() {
			p.thumbLoading = false
			if err != nil || p.bmp != nil || !slices.Contains(p.app.pins, p) {
				return
			}
			p.thumb = thumb
			p.app.refreshPinDesk()
		})
	}()
	return nil
}

func (p *pin) syncVisibility() {
	wantVisible := !p.hidden && p.group == p.app.pinSpace.active && !p.app.capturing
	if wantVisible && p.deferred && p.img == nil {
		p.loadDeferred()
		return
	}
	if p.win == nil {
		return
	}
	if !wantVisible {
		if p.win.IsVisible() {
			p.win.Hide()
		}
	} else if !p.win.IsVisible() {
		p.win.ShowInactive()
	}
}

func (p *pin) setHidden(hidden bool) {
	p.hidden = hidden
	p.syncVisibility()
	p.app.pinsChanged()
}

func (p *pin) setTransient(transient bool) {
	if !transient && len(p.text) > pinTextSaveLimit {
		return
	}
	p.transient = transient
	p.app.pinsChanged()
}

func pinPosition(at image.Point, size image.Point, areas []image.Rectangle, nearest image.Rectangle) image.Point {
	for _, area := range areas {
		if at.In(area) {
			return at
		}
	}
	if nearest.Empty() {
		return at
	}
	return image.Pt(min(max(at.X, nearest.Min.X), nearest.Max.X-min(40, nearest.Dx(), size.X)),
		min(max(at.Y, nearest.Min.Y), nearest.Max.Y-min(32, nearest.Dy(), size.Y)))
}

func restorePinPosition(at image.Point, size image.Point) image.Point {
	var areas []image.Rectangle
	toRect := func(b mygo.Rectangle) image.Rectangle { return image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height) }
	for _, display := range mygo.Screen.Displays() {
		areas = append(areas, toRect(display.WorkArea))
	}
	nearest := mygo.Screen.DisplayNearestPoint(mygo.Point{X: at.X, Y: at.Y})
	return pinPosition(at, size, areas, toRect(nearest.WorkArea))
}
