package app

import (
	"bytes"
	"crypto/rand"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPinWorkspaceSnapshot(t *testing.T) {
	store := &pinStore{dir: t.TempDir()}
	img := image.NewRGBA(image.Rect(0, 0, 3, 5))
	img.SetRGBA(2, 3, color.RGBA{R: 11, G: 37, B: 75, A: 95})
	entry := pinRecord{ID: rand.Text(), Asset: rand.Text(), Group: "资料", X: -341, Y: 83, Zoom: 2.5,
		Opacity: .65, Hidden: true, OnTop: true, Passthrough: true, NoHighlight: true, Gray: true, Inverted: true, Text: "原文\n#AABBCC"}
	index := pinIndex{Version: 1, Groups: []string{defaultPinGroup, "资料"}, Active: "资料", Pins: []pinRecord{entry}}
	path := store.assetPath(entry.Asset)
	if err := store.save(index, map[string]*image.RGBA{entry.Asset: img}); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && first.Mode().Perm() != 0o600 {
		t.Fatalf("asset permissions: %o", first.Mode().Perm())
	}
	index.Pins[0].X++
	if err := store.save(index, nil); err != nil {
		t.Fatal("metadata-only save:", err)
	}
	if second, err := os.Stat(path); err != nil || !os.SameFile(first, second) {
		t.Fatal("changing metadata replaced an unchanged image", err)
	}
	loaded, pins, err := store.load()
	if err != nil || !reflect.DeepEqual(index, loaded) || len(pins) != 1 {
		t.Fatalf("wrong snapshot: %+v, %v", loaded, err)
	}
	if !bytes.Equal(img.Pix, pins[0].source.Pix) || !bytes.Equal(filterPin(img, true, true).Pix, pins[0].image.Pix) {
		t.Fatal("restored transparent or filtered pixels changed")
	}

	index.Pins[0].Asset = rand.Text()
	if err := store.save(index, nil); err == nil {
		t.Fatal("accepted a snapshot without its image")
	}
	if got, _, err := store.load(); err != nil || !reflect.DeepEqual(got, loaded) {
		t.Fatalf("failed write replaced last good snapshot: %+v, %v", got, err)
	}
	if err := store.save(index, map[string]*image.RGBA{index.Pins[0].Asset: img}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("old raster was retained after replacement: %v", err)
	}
	index.Pins = nil
	if err := store.save(index, nil); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(filepath.Join(store.dir, "images")); err != nil || len(files) != 0 {
		t.Fatalf("removed pin assets were retained: %v, %v", files, err)
	}
}

func TestPinWorkspaceRejectsInvalidIndex(t *testing.T) {
	valid := func() pinIndex {
		return pinIndex{Version: 1, Groups: []string{defaultPinGroup, "Work"}, Active: "Work", Pins: []pinRecord{
			{ID: rand.Text(), Asset: rand.Text(), Group: "Work", Zoom: 1, Opacity: 1},
		}}
	}
	for name, mutate := range map[string]func(*pinIndex){
		"future version":  func(index *pinIndex) { index.Version++ },
		"escape path":     func(index *pinIndex) { index.Pins[0].Asset = "../../outside" },
		"duplicate group": func(index *pinIndex) { index.Groups = append(index.Groups, "work") },
		"unknown group":   func(index *pinIndex) { index.Pins[0].Group = "不存在" },
		"off limits":      func(index *pinIndex) { index.Pins[0].Zoom = 90 },
		"duplicate pins":  func(index *pinIndex) { index.Pins = append(index.Pins, index.Pins[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			index := valid()
			mutate(&index)
			if index.validate() == nil {
				t.Fatal("corrupt workspace was accepted")
			}
		})
	}
}

func TestRestorePinPositionAfterUnplug(t *testing.T) {
	mainArea, otherArea := image.Rect(0, 30, 1400, 900), image.Rect(-800, 25, 0, 650)
	at, size := image.Pt(-450, 130), image.Pt(160, 90)
	if actual := pinPosition(at, size, []image.Rectangle{mainArea, otherArea}, otherArea); actual != at {
		t.Fatalf("negative coordinates on connected display changed: %v", actual)
	}
	if actual := pinPosition(at, size, []image.Rectangle{mainArea}, mainArea); actual != image.Pt(0, 130) {
		t.Fatalf("unplugged display left an unreachable pin: %v", actual)
	}
}

func TestPinDeskSelectionAndGroups(t *testing.T) {
	application := &app{pinSpace: newPinWorkspace()}
	application.pinSpace.groups = append(application.pinSpace.groups, "资料")
	desk := &pinDesk{app: application}
	application.pinSpace.desk = desk
	desk.resetGroup(defaultPinGroup)
	img := image.NewRGBA(image.Rect(0, 0, 80, 60))
	for range 2 {
		pinned := application.newPin(pinRecord{ID: rand.Text(), Asset: rand.Text(), Group: defaultPinGroup, Zoom: 1, Opacity: 1}, img, img, nil)
		pinned.bmp = ui.NewBitmap(img)
	}
	tester := ui.NewTester(desk.view, 800, 560)
	click := func(name string) {
		t.Helper()
		if err := tester.Click(name); err != nil {
			t.Fatal(err)
		}
	}
	click("全选")
	click("隐藏")
	if len(desk.selected()) != 2 || !application.pins[0].hidden || !application.pins[1].hidden {
		t.Fatal("selection or batch hide did not affect both pins")
	}
	click("移动到分组")
	if desk.chosen.Len() != 0 || application.pins[0].group != "资料" || !tester.HasText("本组暂无贴图。截图后贴图，或从剪贴板添加。") {
		t.Fatal("moving the selection left stale items in the list")
	}
	for range 3 {
		tester.Frame()
	}
	click("资料")
	click("全选")
	click("显示")
	click("删除")
	click("确认删除")
	if desk.group != defaultPinGroup || len(application.pins) != 2 || application.pins[1].hidden || application.pins[1].group != defaultPinGroup {
		t.Fatal("deleting a group lost or hid its pins")
	}
	tester.SetSize(730, 460)
	tester.SetDark(true)
	tester.Frame()
}
