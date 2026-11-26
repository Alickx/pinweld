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
)

// renderSelection renders the selection and its annotations as the picture
// to copy, save or pin: the frozen pixels of every display it covers, at the
// scale of the display it starts on, with what was drawn on them.
func (s *session) renderSelection() *image.RGBA {
	if !s.hasSel || s.sel.W < 1 || s.sel.H < 1 {
		return nil
	}
	sel := s.sel
	scale := float32(1)
	if a := s.anchor(); a != nil && a.shot != nil && a.shot.Display.Scale > 0 {
		scale = float32(a.shot.Display.Scale)
	}
	base := s.compose(sel, float64(scale))
	if base == nil {
		return nil
	}
	bitmap := ui.NewBitmap(base)
	list := s.annots.list
	w, h := float32(max(round(sel.W), 1)), float32(max(round(sel.H), 1))
	return ui.Render(func(c *ui.Context) {
		ui.Box(c).Size(w, h).Draw(func(p *ui.Painter, r ui.Rect) {
			// The pixels of the screens, as they were.
			p.ImageRegion(bitmap, ui.Rect{}, ui.Rect{W: w, H: h}, ui.ImageOptions{})
			p.Clip(ui.Rect{W: w, H: h}, 0, func() {
				paintAnnots(p, list, sel.X, sel.Y)
			})
		})
	}, int(w), int(h), scale)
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

// copyAndClose puts the selection on the clipboard and closes the capture.
func (s *session) copyAndClose() {
	img := s.renderSelection()
	if img == nil {
		return
	}
	data, err := encodePNG(img)
	if err != nil {
		s.flash("编码失败：" + err.Error())
		s.refresh(nil)
		return
	}
	if err := mygo.Clipboard.WriteImage(data); err != nil {
		s.flash("复制失败：" + err.Error())
		s.refresh(nil)
		return
	}
	// Hand the picture to the system, so that it stays on the clipboard
	// after the app quits.
	go mygo.Clipboard.Flush()
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	s.app.remember(img, s.outputScale(), "复制")
	s.close()
	s.app.notify("已复制到剪贴板", fmt.Sprintf("%d × %d", w, h))
}

// saveAndClose asks where the selection goes, and writes it there.
func (s *session) saveAndClose() {
	img := s.renderSelection()
	if img == nil {
		return
	}
	data, err := encodePNG(img)
	if err != nil {
		s.flash("编码失败：" + err.Error())
		s.refresh(nil)
		return
	}
	name := "截图_" + time.Now().Format("2006-01-02_15-04-05") + ".png"
	dir := s.app.saveDir()
	a := s.app
	scale := s.outputScale()
	s.close()
	go func() {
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
