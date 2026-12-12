package app

import (
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const idleReclaimDelay = 5 * time.Second

var tuneMemoryOnce sync.Once

// tuneRuntimeMemory configures a tighter default GOGC for a long-lived desktop
// tray app whose workload consists of short multi-megabyte screenshot bursts
// separated by long idle periods. Respects an explicit GOGC env override.
func tuneRuntimeMemory() {
	tuneMemoryOnce.Do(func() {
		if _, custom := os.LookupEnv("GOGC"); !custom {
			debug.SetGCPercent(50)
		}
	})
}

func (a *app) idleForReclaim() bool {
	return a.sess == nil && !a.capturing && a.scroll == nil && a.history == nil && a.workbench == nil
}

// scheduleMemoryReclaim debounces a background GC + FreeOSMemory pass after
// heavy image-holding sessions close so idle RSS returns to baseline promptly.
func (a *app) scheduleMemoryReclaim() {
	if a == nil {
		return
	}
	a.reclaimMu.Lock()
	defer a.reclaimMu.Unlock()
	if a.reclaimTimer != nil {
		a.reclaimTimer.Stop()
	}
	a.reclaimTimer = time.AfterFunc(idleReclaimDelay, func() {
		mygo.RunOnMain(func() {
			if !a.idleForReclaim() {
				return
			}
			go func() {
				runtime.GC()
				debug.FreeOSMemory()
			}()
		})
	})
}

func (a *app) stopMemoryReclaim() {
	if a == nil {
		return
	}
	a.reclaimMu.Lock()
	if a.reclaimTimer != nil {
		a.reclaimTimer.Stop()
		a.reclaimTimer = nil
	}
	a.reclaimMu.Unlock()
}
