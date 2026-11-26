package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"snipaste/internal/screen"
)

// renderJob is what rendering a selection needs, taken while the capture is
// still up: the capture closes at once and the render runs behind it, off
// the main thread.
type renderJob struct {
	sel    box
	scale  float32
	shots  []screen.Shot
	annots []annot
}

// renderJob takes the selection, its annotations and the frozen displays, or
// returns nil when there is nothing to render.
func (s *session) renderJob() *renderJob {
	if !s.hasSel || s.sel.W < 1 || s.sel.H < 1 {
		return nil
	}
	scale := float32(s.outputScale())
	if scale <= 0 {
		scale = 1
	}
	return &renderJob{
		sel:    s.sel,
		scale:  scale,
		shots:  s.shots(),
		annots: append([]annot(nil), s.annots.list...),
	}
}

// render draws the job as the picture to copy, save or pin: the frozen
// pixels of every display it covers, at the scale of the display it starts
// on, with what was drawn on them.
func (j *renderJob) render() *image.RGBA {
	base := compose(j.sel, float64(j.scale), j.shots)
	if base == nil {
		return nil
	}
	bitmap := ui.NewBitmap(base)
	w, h := float32(max(round(j.sel.W), 1)), float32(max(round(j.sel.H), 1))
	return ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(w, h).Draw(func(p *ui.Painter, r ui.Rect) {
			// The pixels of the screens, as they were.
			p.ImageRegion(bitmap, ui.Rect{}, ui.Rect{W: w, H: h}, ui.ImageOptions{})
			p.Clip(ui.Rect{W: w, H: h}, 0, func() {
				paintAnnots(p, j.annots, j.sel.X, j.sel.Y)
			})
		})
	}, int(w), int(h), j.scale)
}

// renderSelection renders the selection now, on the calling goroutine, for
// the callers that need the picture before they go on.
func (s *session) renderSelection() *image.RGBA {
	job := s.renderJob()
	if job == nil {
		return nil
	}
	return job.render()
}

// shots returns the frozen picture of every display, as the capture holds
// them.
func (s *session) shots() []screen.Shot {
	shots := make([]screen.Shot, 0, len(s.overlays))
	for _, o := range s.overlays {
		if o.shot != nil {
			shots = append(shots, *o.shot)
		}
	}
	return shots
}

// encodePNG returns the PNG of an image.
func encodePNG(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// overlay wrappers, so that a button of one display acts on the capture the
// others share.

func (o *overlay) copyAndClose() { o.sess.copyAndClose() }
func (o *overlay) saveAndClose() { o.sess.saveAndClose() }
func (o *overlay) pinAndClose()  { o.sess.pinAndClose() }
func (o *overlay) recognize()    { o.sess.recognize() }

// copyAndClose puts the selection on the clipboard and closes the capture at
// once: the render and the encode run behind the window, which is what used
// to hold the main thread for half a second.
func (s *session) copyAndClose() {
	job := s.renderJob()
	if job == nil {
		return
	}
	a := s.app
	s.close()
	go func() {
		img := job.render()
		if img == nil {
			a.notify("复制失败", "选区是空的")
			return
		}
		data, err := encodePNG(img)
		if err != nil {
			a.notify("编码失败", err.Error())
			return
		}
		if err := mygo.Clipboard.WriteImage(data); err != nil {
			a.notify("复制失败", err.Error())
			return
		}
		// Hand the picture to the system, so that it stays on the clipboard
		// after the app quits.
		go mygo.Clipboard.Flush()
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		mygo.RunOnMain(func() { a.remember(img, float64(job.scale), "复制") })
		a.notify("已复制到剪贴板", fmt.Sprintf("%d × %d", w, h))
	}()
}

// saveAndClose asks where the selection goes, and writes it there: the
// capture closes first, and the render and the encode run behind it.
func (s *session) saveAndClose() {
	job := s.renderJob()
	if job == nil {
		return
	}
	name := "截图_" + time.Now().Format("2006-01-02_15-04-05") + ".png"
	dir := s.app.saveDir()
	a := s.app
	scale := float64(job.scale)
	s.close()
	go func() {
		img := job.render()
		if img == nil {
			return
		}
		data, err := encodePNG(img)
		if err != nil {
			a.notify("编码失败", err.Error())
			return
		}
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       "保存截图",
			DefaultPath: filepath.Join(dir, name),
			Filters:     []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}},
		})
		if err != nil || path == "" {
			return
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			a.notify("保存失败", err.Error())
			return
		}
		a.notify("已保存", path)
		mygo.RunOnMain(func() { a.remember(img, scale, "保存") })
	}()
}

// pinAndClose puts the selection on the screen as a pinned picture, where it
// was taken, and closes the capture.
func (s *session) pinAndClose() {
	img := s.renderSelection()
	if img == nil {
		return
	}
	// Where the selection was, in screen coordinates.
	at := image.Pt(int(round(s.sel.X)), int(round(s.sel.Y)))
	scale := 1.0
	if a := s.anchor(); a != nil && a.shot != nil && a.shot.Display.Scale > 0 {
		scale = a.shot.Display.Scale
	}
	a := s.app
	a.remember(img, scale, "贴图")
	s.close()
	a.pinImage(img, at, scale)
}

func (s *session) outputScale() float64 {
	if a := s.anchor(); a != nil && a.shot != nil && a.shot.Display.Scale > 0 {
		return a.shot.Display.Scale
	}
	return 1
}
