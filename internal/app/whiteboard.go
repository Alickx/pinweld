package app

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// boardSelSpan is the frame a board reports as selected: an endless canvas
// is always "inside" it, so the tools that clamp to a selection let content
// go anywhere. Nothing draws this frame.
const boardSelSpan = 1_000_000

func (a *app) whiteboardItem() *mygo.MenuItem {
	return &mygo.MenuItem{Label: "新建白板", Click: func(*mygo.MenuItem, *mygo.Window) { a.openWhiteboard() }}
}

// newBoardProject makes the blank canvas a whiteboard starts with: an
// endless board with a faint grid, whose content is drawn on demand rather
// than kept in one fixed bitmap.
func newBoardProject() *captureProject {
	return &captureProject{
		base:       image.NewRGBA(image.Rect(0, 0, 1, 1)),
		size:       box{W: 1, H: 1},
		scale:      1,
		Background: &boardBackground{Pattern: boardGrid, Theme: boardWhite},
	}
}

func blankProject(width, height int, transparent bool) *captureProject {
	base := image.NewRGBA(image.Rect(0, 0, width, height))
	if !transparent {
		draw.Draw(base, base.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	}
	return flatProject(base, 1)
}

func (a *app) openWhiteboard() {
	if a.sess != nil || a.capturing {
		if a.sess != nil && a.sess.whiteboard && a.sess.active != nil && a.sess.active.win != nil {
			a.sess.active.win.Focus()
		}
		return
	}
	a.cancelDelay()
	project := newBoardProject()
	area := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	width, height := min(960, area.Width-32), min(700, area.Height-48)
	if width < 320 || height < 280 {
		a.notify("无法打开白板", "当前屏幕没有足够的编辑空间。")
		return
	}
	s := &session{app: a, project: project, whiteboard: true}
	s.editor = a.newEditor()
	s.sel = box{X: -boardSelSpan / 2, Y: -boardSelSpan / 2, W: boardSelSpan, H: boardSelSpan}
	s.hasSel = true
	s.canvas = boardView{zoom: 1}
	s.useTool(toolSelect)
	// A copy made before the board opened, or in another app while it is
	// open, is what the next paste should use, not an annotation copied in
	// some earlier capture.
	a.copiedAnnot, a.pastedMarks = nil, 0
	s.clipboardStop = mygo.Clipboard.OnChanged(func() {
		if a.copiedAnnot != nil {
			a.copiedAnnot = nil
		}
	})
	keys := a.keys()
	s.flash(keys.keyHint("paste-mark") + " 粘贴截图 · 拖动图片移动，角点缩放 · 滚轮平移，⌘滚轮缩放 · " + keys.keyHint("board-fit") + " 适应窗口")
	o := newOverlay(s, project.shot(), image.Rect(0, 0, width, height))
	o.ready = true
	s.overlays, s.active, a.sess = []*overlay{o}, o, s
	win := mygo.NewWindow(mygo.WindowOptions{Title: "白板",
		Width: width, Height: height, MinWidth: 320, MinHeight: 280, Content: ui.View(func(c *ui.Context) {
			o.projectSize()
			o.view(c)
		})})
	o.win = win
	o.stopTabletInput = bindTabletInput(o)
	win.OnClosed(func() {
		o.win = nil
		if a.sess == s {
			s.close()
		}
	})
}
