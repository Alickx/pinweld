package main

import (
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"snipaste/internal/fileutil"
)

type captureDelay struct{ timer *time.Timer }

func (a *app) delayItem() *mygo.MenuItem {
	items := make([]*mygo.MenuItem, 0, 5)
	for _, seconds := range []int{3, 5, 10} {
		items = append(items, &mygo.MenuItem{Label: itoa(seconds) + " 秒", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.delayCapture(time.Duration(seconds) * time.Second)
		}})
	}
	items = append(items, mygo.Separator(), &mygo.MenuItem{Label: "取消定时截图", Click: func(*mygo.MenuItem, *mygo.Window) {
		a.cancelDelay()
	}})
	return &mygo.MenuItem{Label: "延迟截图", Submenu: items}
}

func (a *app) delayCapture(delay time.Duration) {
	if a.capturing || a.sess != nil {
		return
	}
	a.cancelDelay()
	pending := &captureDelay{}
	a.delay = pending
	pending.timer = time.AfterFunc(delay, func() {
		mygo.RunOnMain(func() {
			if a.delay == pending {
				a.delay = nil
				a.freeze(box{})
			}
		})
	})
}

func (a *app) cancelDelay() bool {
	if a.delay == nil {
		return false
	}
	a.delay.timer.Stop()
	a.delay = nil
	return true
}

func (a *app) repeatItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "重复上次区域", Accelerator: a.prefs.RepeatShortcut, Click: func(*mygo.MenuItem, *mygo.Window) {
		a.repeatCapture()
	}}
}

func (a *app) repeatCapture() {
	if a.capturing || a.sess != nil {
		return
	}
	a.cancelDelay()
	if a.lastRegion.empty() {
		a.notify("没有上次区域", "先成功复制、保存或贴一张截图。")
		return
	}
	a.freeze(a.lastRegion)
}

func (a *app) loadRegion(path string) {
	a.lastRegionPath = path
	var region box
	if loadJSON(path, &region) && validRegion(region) {
		a.lastRegion = region
	}
}

func validRegion(region box) bool {
	for _, value := range []float32{region.X, region.Y, region.W, region.H} {
		if math.IsNaN(float64(value)) || abs(value) > 100000 {
			return false
		}
	}
	return !region.empty()
}

func (a *app) recordRegion(region box) {
	a.lastRegion = region
	a.regionWrite.save(&a.historyJobs, a.lastRegionPath, region)
}

func (a *app) rememberColors(colors [toolCount]ui.Color) {
	if colors == a.annotColors {
		return
	}
	a.annotColors = colors
	if a.lastRegionPath != "" {
		a.colorWrite.save(&a.historyJobs, filepath.Join(filepath.Dir(a.lastRegionPath), "annot-colors.json"), colors)
	}
}

func loadJSON(path string, target any) bool {
	data, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(data, target) == nil
}

type localWrite struct {
	mu      sync.Mutex
	version atomic.Uint64
}

func (w *localWrite) save(jobs *sync.WaitGroup, path string, value any) {
	if path == "" {
		return
	}
	version := w.version.Add(1)
	jobs.Add(1)
	go func() {
		defer jobs.Done()
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.version.Load() != version {
			return
		}
		data, err := json.Marshal(value)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(path), 0o700)
		}
		if err == nil {
			err = fileutil.WriteFile(path, data, 0o600)
		}
		if err != nil {
			log.Printf("local state %s: %v", filepath.Base(path), err)
		}
	}()
}
