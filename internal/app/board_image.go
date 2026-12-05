package app

import (
	"bytes"
	"errors"
	"image"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

var (
	errBoardImageLimit = errors.New("图片数量超出上限")
	errBoardImageFull  = errors.New("白板剩余空间不足")
	errBoardImageEmpty = errors.New("白板是空的")
)

// The limits of a whiteboard: a board is a place for a handful of pictures,
// not for a photo library, and each one is kept both as pixels and as a
// bitmap.
const (
	boardImageLimit       = 64
	boardImagePixelBudget = 96_000_000
	boardImageMinSide     = 12
)

// boardImageStats returns how many pictures a board holds and how many
// pixels they add up to.
func (s *session) boardImageStats() (count, pixels int) {
	for _, mark := range s.annots.list {
		if mark.tool != toolImage {
			continue
		}
		count++
		if size := mark.image().size(); size.X > 0 && size.Y > 0 {
			pixels += size.X * size.Y
		}
	}
	return count, pixels
}

// boardViewBox returns the part of the board the active window shows, in
// project points, or a nominal box when there is no window yet.
func (s *session) boardViewBox() box {
	if o := s.active; o != nil && o.sess == s && o.size.X > 0 && o.size.Y > 0 {
		return o.boardVisibleCanvas()
	}
	return box{X: -400, Y: -300, W: 800, H: 600}
}

// boardViewCenterProject returns the project point in the middle of what
// the window shows.
func (s *session) boardViewCenterProject() pt { return s.boardViewBox().center() }

// boardImageRect returns where a picture of natural pixels goes when it is
// put at at: its size in project points, scaled down to fit the part of the
// board on show so that a screenshot never lands larger than the window.
func boardImageRect(natural image.Point, at pt, view box, scale float32) box {
	if natural.X <= 0 || natural.Y <= 0 {
		return box{}
	}
	if scale <= 0 {
		scale = 1
	}
	w, h := float32(natural.X)/scale, float32(natural.Y)/scale
	if !view.empty() {
		fit := min(1, view.W*0.82/w, view.H*0.82/h)
		w, h = max(w*fit, 1), max(h*fit, 1)
	}
	return box{X: at.X - w/2, Y: at.Y - h/2, W: w, H: h}
}

// insertBoardImage puts img on the board at at, scaled to fit what is on
// show, and leaves it selected for moving and stretching.
func (s *session) insertBoardImage(img *image.RGBA, at pt) bool {
	if s.project == nil || img == nil || img.Bounds().Empty() || s.mode != modeIdle ||
		s.textResize != nil || (s.active != nil && s.active.text != nil) {
		return false
	}
	count, pixels := s.boardImageStats()
	size := img.Bounds().Size()
	if count >= boardImageLimit {
		s.flash("白板上的图片已达上限（" + itoa(boardImageLimit) + " 张）")
		s.refresh(nil)
		return false
	}
	if pixels+size.X*size.Y > boardImagePixelBudget {
		s.flash("白板剩余空间不足，请先删除一些图片")
		s.refresh(nil)
		return false
	}
	r := boardImageRect(size, at, s.boardViewBox(), s.project.scale)
	if r.empty() {
		return false
	}
	mark := annot{tool: toolImage, from: pt{X: r.X, Y: r.Y}, to: pt{X: r.maxX(), Y: r.maxY()},
		data: imageMark{pixels: img, bitmap: ui.NewBitmap(img)}}
	s.useTool(toolSelect)
	s.annots.add(mark)
	s.annots.selectAt(len(s.annots.list) - 1)
	s.flash("已插入图片 · 拖动移动，拖动角点缩放，Shift 等比")
	s.refresh(nil)
	return true
}

// placeBoardImage puts a picture from outside the board in the middle of
// what is on show.
func (s *session) placeBoardImage(img *image.RGBA) bool {
	return s.placeBoardImageAt(img, s.boardViewCenterProject())
}

// placeBoardImageAt puts a picture from outside the board at at, stepping
// each one so that it does not hide the last.
func (s *session) placeBoardImageAt(img *image.RGBA, at pt) bool {
	view := s.boardViewBox()
	if s.boardPastes > 0 {
		step := float32(min(pasteStep*s.boardPastes, max(int(view.W)/3, 1)))
		at.X += step
		at.Y += step
	}
	if !s.insertBoardImage(img, at) {
		return false
	}
	s.boardPastes++
	return true
}

// pasteBoardImage inserts the picture on the clipboard. Reading the
// clipboard is slow, so it runs behind the window and the picture arrives
// on the next frame.
func (s *session) pasteBoardImage() bool {
	if s.app == nil || s.project == nil || s.mode != modeIdle || s.importing {
		return false
	}
	s.importing = true
	s.flash("正在读取剪贴板图片…")
	s.refresh(nil)
	go func() {
		images, err := readBoardClipboard()
		mygo.RunOnMain(func() {
			if s.app == nil || s.app.sess != s || s.project == nil {
				return
			}
			s.importing = false
			switch {
			case err != nil:
				s.flash("剪贴板图片无法使用：" + err.Error())
			case len(images) == 0:
				s.flash("剪贴板里没有图片")
			default:
				for _, img := range images {
					if !s.placeBoardImage(img) {
						break
					}
				}
			}
			s.refresh(nil)
		})
	}()
	return true
}

// readBoardClipboard reads the pictures the system clipboard holds,
// whether as image data or as copied image files.
func readBoardClipboard() ([]*image.RGBA, error) {
	if data := mygo.Clipboard.ReadImage(); len(data) > 0 {
		img, err := readImage(bytes.NewReader(data), imagePixelLimit)
		if err != nil {
			return nil, err
		}
		return []*image.RGBA{img}, nil
	}
	paths, err := mygo.Clipboard.ReadFiles()
	if err != nil || len(paths) == 0 {
		return nil, nil
	}
	var images []*image.RGBA
	for _, path := range paths {
		if len(images) >= boardImageLimit {
			break
		}
		if img, readErr := readImageFile(path, imagePixelLimit); readErr == nil {
			images = append(images, img)
		}
	}
	return images, nil
}

// dropBoardImages imports the pictures dropped on the board, each placed in
// turn so that they do not cover one another.
func (s *session) dropBoardImages(data transfer.Data) {
	if s.app == nil || s.project == nil || s.importing {
		return
	}
	count, pixels := s.boardImageStats()
	limit, budget := boardImageLimit-count, boardImagePixelBudget-pixels
	if limit <= 0 || budget <= 0 {
		s.flash("白板上的图片已达上限")
		s.refresh(nil)
		return
	}
	// Put the first picture where it was dropped when the pointer is known,
	// and stack the rest after it.
	anchor := pt{}
	hasAnchor := false
	if o := s.active; o != nil && o.ptrKnown && o.sess == s {
		anchor, hasAnchor = o.toScreen(o.ptr), true
	}
	s.importing = true
	s.flash("正在导入图片…")
	s.refresh(nil)
	go func() {
		images, err := readImageDrop(data, limit, budget)
		mygo.RunOnMain(func() {
			if s.app == nil || s.app.sess != s || s.project == nil {
				return
			}
			s.importing = false
			if err != nil {
				s.flash("导入图片失败：" + err.Error())
			} else {
				for _, img := range images {
					if hasAnchor {
						s.placeBoardImageAt(img, anchor)
					} else {
						s.placeBoardImage(img)
					}
				}
			}
			s.refresh(nil)
		})
	}()
}

// chooseBoardImage asks for local pictures and puts them on the board.
func (s *session) chooseBoardImage() {
	if s.app == nil || s.project == nil || s.importing || s.active == nil || s.active.win == nil {
		return
	}
	win := s.active.win
	count, pixels := s.boardImageStats()
	s.importing = true
	s.flash("正在打开图片…")
	s.refresh(nil)
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "插入图片", Multiple: true, Filters: imageExtensions})
		var images []*image.RGBA
		if err == nil && len(paths) > 0 && boardImagePixelBudget-pixels <= 0 {
			err = errBoardImageFull
		}
		if err == nil {
			for _, path := range paths {
				if len(images) >= boardImageLimit-count {
					err = errBoardImageLimit
					break
				}
				img, readErr := readImageFile(path, min(imagePixelLimit, boardImagePixelBudget-pixels))
				if readErr != nil {
					err = readErr
					break
				}
				pixels += img.Bounds().Dx() * img.Bounds().Dy()
				images = append(images, img)
			}
		}
		mygo.RunOnMain(func() {
			if s.app == nil || s.app.sess != s || s.project == nil {
				return
			}
			s.importing = false
			if err != nil {
				s.flash("导入图片失败：" + err.Error())
			} else {
				for _, img := range images {
					s.placeBoardImage(img)
				}
			}
			s.refresh(nil)
		})
	}()
}

// copyImageMark puts the selected picture on the system clipboard, so that
// it can go to another app or come back as another object.
func (s *session) copyImageMark(index int) bool {
	if index < 0 || index >= len(s.annots.list) || s.app == nil {
		return false
	}
	mark := s.annots.list[index]
	pixels := mark.image().pixels
	if mark.tool != toolImage || pixels == nil {
		return false
	}
	s.app.copiedAnnot = nil
	s.flash("正在复制图片…")
	s.refresh(nil)
	go func() {
		data, err := encodePNG(pixels)
		if err == nil {
			err = mygo.Clipboard.WriteImage(data)
		}
		if err == nil {
			go mygo.Clipboard.Flush()
		}
		mygo.RunOnMain(func() {
			if s.app == nil || s.app.sess != s {
				return
			}
			if err != nil {
				s.flash("复制图片失败：" + err.Error())
			} else {
				s.flash("已复制图片 · " + s.app.keys().keyHint("paste-mark") + " 粘贴为另一张")
			}
			s.refresh(nil)
		})
	}()
	return true
}

// copyBoardImage puts the whole board on the clipboard and leaves it open,
// which a board meant for showing needs: copying is not closing it.
func (s *session) copyBoardImage() {
	if s.app == nil || s.copying || s.mode != modeIdle {
		return
	}
	job := s.renderJob()
	if job == nil {
		s.flash("白板还没有可复制的内容")
		s.refresh(nil)
		return
	}
	s.copying = true
	s.flash("正在复制白板…")
	s.refresh(nil)
	go func() {
		img, _ := job.output(false)
		var err error
		var data []byte
		if img == nil {
			err = errBoardImageEmpty
		} else if data, err = encodePNG(img); err == nil {
			err = mygo.Clipboard.WriteImage(data)
		}
		if err == nil {
			go mygo.Clipboard.Flush()
		}
		mygo.RunOnMain(func() {
			if s.app == nil || s.app.sess != s {
				return
			}
			s.copying = false
			if err != nil {
				s.flash("复制白板失败：" + err.Error())
			} else {
				// The clipboard now holds the board picture, not an
				// annotation copied earlier.
				s.app.copiedAnnot = nil
				s.flash("白板已复制到剪贴板")
			}
			s.refresh(nil)
		})
	}()
}

// arrangeBoardMark moves the annotation at index through the stack: dir -1
// sends it back one, 1 brings it forward one, -2 sends it to the back and 2
// brings it to the front.
func (s *session) arrangeBoardMark(index, dir int) {
	if index < 0 || index >= len(s.annots.list) {
		return
	}
	target := index
	switch dir {
	case -1:
		target = max(index-1, 0)
	case 1:
		target = min(index+1, len(s.annots.list)-1)
	case -2:
		target = 0
	case 2:
		target = len(s.annots.list) - 1
	default:
		return
	}
	if target == index {
		return
	}
	s.annots.change(movedAnnot(s.annots.list, index, target))
	s.annots.selectAt(target)
	s.refresh(nil)
}

// movedAnnot returns list with the annotation at from at to, the others
// keeping their order.
func movedAnnot(list []annot, from, to int) []annot {
	if from < 0 || from >= len(list) || to < 0 || to >= len(list) || from == to {
		return append([]annot(nil), list...)
	}
	next := make([]annot, 0, len(list))
	next = append(next, list[:from]...)
	next = append(next, list[from+1:]...)
	next = append(next, annot{})
	copy(next[to+1:], next[to:])
	next[to] = list[from]
	return next
}
