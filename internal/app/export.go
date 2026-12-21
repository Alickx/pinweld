package app

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"time"

	"github.com/egoist/mygo"
	"pinweld/internal/screen"
)

// renderJob is what rendering a selection needs, taken while the capture is
// still up: the capture closes at once and the render runs behind it, off
// the main thread.
type renderJob struct {
	sel        box
	scale      float32
	shots      []screen.Shot
	annots     []annot
	watermark  *watermarkLayer
	replayed   *image.RGBA
	base       *image.RGBA
	background *boardBackground
	beautify   *beautifyStyle
	skipRegion bool
	rounded    bool
}

// renderJob takes the selection, its annotations and the frozen displays, or
// returns nil when there is nothing to render.
func (s *session) renderJob() *renderJob {
	if s.blurBusy || s.mode != modeIdle || s.dimensions != nil {
		return nil
	}
	if replay := s.replay; replay != nil {
		if replay.img == nil || replay.loading {
			return nil
		}
		return &renderJob{sel: replay.displayBox(), scale: float32(replay.entry.Scale), replayed: replay.img}
	}
	scale := float32(s.outputScale())
	if scale <= 0 {
		scale = 1
	}
	var background *boardBackground
	if bg := s.boardBackground(); bg != nil {
		copied := *bg
		background = &copied
	}
	if s.whiteboard {
		// An endless board is exported as the box its content covers, with
		// a margin of paper around it: the whole thing, however far it
		// spread, drawn on a blank sheet rather than one fixed canvas.
		bounds := s.boardContentBounds()
		if bounds.empty() {
			return nil
		}
		bounds = bounds.grow(boardExportMargin)
		w := int(math.Ceil(float64(bounds.W * scale)))
		h := int(math.Ceil(float64(bounds.H * scale)))
		if w <= 0 || h <= 0 || int64(w)*int64(h) > 60_000_000 {
			return nil
		}
		return &renderJob{
			sel:        bounds,
			scale:      scale,
			annots:     append([]annot(nil), s.annots.list...),
			watermark:  s.activeWatermark(),
			base:       image.NewRGBA(image.Rect(0, 0, w, h)),
			background: background,
			skipRegion: true,
		}
	}
	if !s.hasSel || s.sel.empty() {
		return nil
	}
	job := &renderJob{
		sel:       s.sel,
		scale:     scale,
		shots:     s.shots(),
		annots:    append([]annot(nil), s.annots.list...),
		watermark: s.activeWatermark(),
		base:      s.projectBase(), background: background, skipRegion: s.windowCapture, rounded: s.rounded,
	}
	// A picture already rendered on a beautified background is done; adding
	// another margin around it would frame the frame.
	if s.beautify && (s.project == nil || !s.project.beautified) {
		job.beautify = s.app.beautifyFor(float64(scale))
	}
	return job
}

// beautifyFor resolves the configured screenshot look for an output at scale.
func (a *app) beautifyFor(scale float64) *beautifyStyle {
	if a == nil {
		return nil
	}
	return a.prefs.Beautify.resolve(scale)
}

// render draws the job without the beautification frame: the plain pixels
// used for recognition and content understanding.
func (j *renderJob) render() *image.RGBA {
	img, _ := j.output(false)
	return img
}

// output draws the job. beautify adds the configured background and shadow
// when this capture enabled it, for outputs that leave the app as a finished
// picture: copying and saving.
func (j *renderJob) output(beautify bool) (*image.RGBA, *captureProject) {
	if j.replayed != nil {
		return j.replayed, flatProject(j.replayed, float64(j.scale))
	}
	base := j.base
	if base == nil {
		base = compose(j.sel, float64(j.scale), j.shots)
	}
	if base == nil {
		return nil, nil
	}
	project := &captureProject{base: base, size: box{W: j.sel.W, H: j.sel.H}, scale: j.scale,
		watermark: j.watermark, Background: j.background}
	for _, mark := range j.annots {
		project.marks = append(project.marks, mark.moved(-j.sel.X, -j.sel.Y))
	}
	if j.rounded {
		project.radius = 16
	}
	img := project.render()
	if beautify && j.beautify != nil {
		if styled, err := j.beautify.apply(img); err == nil {
			return styled, j.beautifiedProject(project, styled)
		}
	}
	if hasRedaction(project.marks) {
		return img, flatProject(img, float64(j.scale))
	}
	return img, project
}

// beautifiedProject keeps the annotations editable on the framed picture: the
// base becomes the rendered frame, the marks move with the margin, and the
// project remembers that it is already beautified.
func (j *renderJob) beautifiedProject(source *captureProject, styled *image.RGBA) *captureProject {
	scale := float64(j.scale)
	if scale < 0.25 {
		scale = 0.25
	}
	margin := float32(j.beautify.margin()) / float32(scale)
	if hasRedaction(source.marks) {
		// The frame already carries the redaction, and the project must not
		// keep the pixels under it: store the finished picture alone.
		project := flatProject(styled, scale)
		project.beautified = true
		return project
	}
	project := &captureProject{
		base:       styled,
		size:       box{W: float32(float64(styled.Bounds().Dx()) / scale), H: float32(float64(styled.Bounds().Dy()) / scale)},
		scale:      float32(scale),
		beautified: true,
	}
	for _, mark := range source.marks {
		project.marks = append(project.marks, mark.moved(margin, margin))
	}
	return project
}

// shots returns the frozen picture of every display, as the capture holds
// them.
func (s *session) shots() []screen.Shot {
	if s.project != nil {
		return []screen.Shot{s.project.shot()}
	}
	shots := make([]screen.Shot, 0, len(s.overlays))
	for _, o := range s.overlays {
		if o.shot != nil {
			shots = append(shots, *o.shot)
		}
	}
	return shots
}

// encodePNG returns the PNG of an image using default compression (for disk storage).
func encodePNG(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodePNGFast returns a fast-compressed PNG suitable for transient clipboard
// writes where latency matters far more than a ~15% size difference.
func encodePNGFast(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// overlay wrappers, so that a button of one display acts on the capture the
// others share.

func (o *overlay) copyAndClose() { o.sess.copyAndClose() }
func (o *overlay) saveAndClose() { o.sess.saveAndClose(false) }
func (o *overlay) pinAndClose()  { o.sess.pinAndClose() }

// copyAndClose puts the selection on the clipboard and closes the capture at
// once: the render and the encode run behind the window, which is what used
// to hold the main thread for half a second.
func (s *session) copyAndClose() {
	if s.pinned != nil {
		s.applyProject("复制")
		return
	}
	job := s.renderJob()
	if job == nil {
		return
	}
	a := s.app
	out := a.localOutput()
	s.close()
	go func() {
		img, project := job.output(true)
		if img == nil {
			a.notify("复制失败", "选区是空的")
			return
		}
		data, err := encodePNGFast(img)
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
		mygo.RunOnMain(func() { a.finishOutput(job, img, nil, project, "复制", out) })
	}()
}

// saveAndClose asks where the selection goes, and writes it there: the
// capture closes first, and the render and the encode run behind it.
func (s *session) saveAndClose(quick bool) {
	if s.pinned != nil {
		s.applyProject("保存")
		return
	}
	job := s.renderJob()
	if job == nil {
		return
	}
	a := s.app
	kind := "截图"
	if s.whiteboard {
		kind = "白板"
	}
	out, instant := a.localOutput(), time.Now()
	s.close()
	go func() {
		img, project := job.output(true)
		if img == nil {
			return
		}
		path, encodedPNG, err := out.writeWithPNG(img, nil, kind, instant, quick, nil)
		if err != nil {
			a.notify("保存失败", err.Error())
			return
		}
		if path == "" {
			return
		}
		a.notify("已保存", path)
		mygo.RunOnMain(func() { a.finishOutput(job, img, encodedPNG, project, "保存", out) })
	}()
}

// pinAndClose puts the selection on the screen as a pinned picture, where it
// was taken, and closes the capture.
func (s *session) pinAndClose() {
	job := s.renderJob()
	if job == nil {
		return
	}
	// Where the selection was, in screen coordinates.
	at := image.Pt(int(round(job.sel.X)), int(round(job.sel.Y)))
	if s.whiteboard {
		cursor := mygo.Screen.CursorScreenPoint()
		at = image.Pt(cursor.X, cursor.Y)
	}
	scale := float64(job.scale)
	a := s.app
	out := a.localOutput()
	s.close()
	go func() {
		img, project := job.output(false)
		if img == nil {
			a.notify("贴图失败", "选区是空的")
			return
		}
		mygo.RunOnMain(func() {
			a.finishOutput(job, img, nil, project, "贴图", out)
			a.pinImage(img, at, scale, project, "")
		})
	}()
}

func (s *session) outputScale() float64 {
	if s.project != nil {
		return float64(s.project.scale)
	}
	if s.region.pixelScale > 0 {
		return s.region.pixelScale
	}
	if a := s.anchor(); a != nil && a.shot != nil && a.shot.Display.Scale > 0 {
		return a.shot.Display.Scale
	}
	return 1
}

func (a *app) finishOutput(job *renderJob, img *image.RGBA, encodedPNG []byte, project *captureProject, action string, out localOutput) {
	if job.replayed != nil {
		return
	}
	if !job.skipRegion {
		a.recordRegion(job.sel)
	}
	needAutoSave := out.auto && action != "保存"
	needHistory := a.historyStore != nil && a.prefs.HistoryLimit != 0
	if !needAutoSave {
		a.rememberProjectEncoded(img, encodedPNG, project, action)
		return
	}
	// Share a single PNG encode between history storage and PNG auto-save.
	format, _ := outputFormat(out.format)
	if len(encodedPNG) == 0 && needHistory && format == "PNG" {
		store, limit, flat := a.historyStore, a.prefs.HistoryLimit, a.prefs.FlatHistory
		a.historyJobs.Add(1)
		go func() {
			defer a.historyJobs.Done()
			sharedPNG, err := encodePNG(img)
			if err == nil {
				var projData []byte
				if !flat {
					projData, err = project.encode()
				}
				if err == nil {
					_, err = store.AddProjectEncoded(img, sharedPNG, float64(project.scale), action, limit, projData, project.beautified)
				}
			}
			histErr := err
			path, _, saveErr := out.writeWithPNG(img, sharedPNG, "截图", time.Now(), true, nil)
			mygo.RunOnMain(func() {
				if histErr != nil {
					a.notify("截图历史未保存", histErr.Error())
				}
				if h := a.history; h != nil && h.win != nil {
					h.reload()
				}
				if saveErr != nil {
					a.notify("自动保存失败", saveErr.Error())
				} else {
					a.notify("已自动保存", path)
				}
			})
		}()
		return
	}
	a.rememberProjectEncoded(img, encodedPNG, project, action)
	a.historyJobs.Add(1)
	go func() {
		path, _, err := out.writeWithPNG(img, encodedPNG, "截图", time.Now(), true, nil)
		a.historyJobs.Done()
		if err != nil {
			a.notify("自动保存失败", err.Error())
		} else {
			a.notify("已自动保存", path)
		}
	}()
}

// saveBoard writes a whiteboard to disk and leaves it open: a board is a
// place to keep working in, so saving is not closing it.
func (s *session) saveBoard(quick bool) {
	if s.app == nil || s.saving || s.mode != modeIdle {
		return
	}
	job := s.renderJob()
	if job == nil {
		s.flash("白板还没有可保存的内容")
		s.refresh(nil)
		return
	}
	a := s.app
	out, instant := a.localOutput(), time.Now()
	var parent *mygo.Window
	if s.active != nil {
		parent = s.active.win
	}
	s.saving = true
	s.flash("正在保存白板…")
	s.refresh(nil)
	go func() {
		img, project := job.output(false)
		var path string
		var err error
		if img == nil {
			err = errBoardImageEmpty
		} else if path, err = out.write(img, "白板", instant, quick, parent); err == nil && path != "" {
			a.rememberProject(img, project, "保存")
		}
		mygo.RunOnMain(func() {
			if s.app == nil || s.app.sess != s {
				return
			}
			s.saving = false
			switch {
			case err != nil:
				s.flash("保存白板失败：" + err.Error())
			case path != "":
				s.flash("白板已保存")
				a.notify("已保存", path)
			}
			s.refresh(nil)
		})
	}()
}

// pinBoard puts a copy of the board on the screen and leaves the board open.
func (s *session) pinBoard() {
	if s.app == nil || s.pinning || s.mode != modeIdle {
		return
	}
	job := s.renderJob()
	if job == nil {
		s.flash("白板还没有可贴图的内容")
		s.refresh(nil)
		return
	}
	a := s.app
	at := mygo.Screen.CursorScreenPoint()
	scale := float64(job.scale)
	s.pinning = true
	s.flash("正在生成贴图…")
	s.refresh(nil)
	go func() {
		img, project := job.output(false)
		var err error
		if img == nil {
			err = errBoardImageEmpty
		}
		mygo.RunOnMain(func() {
			if s.app == nil || s.app.sess != s {
				return
			}
			s.pinning = false
			if err != nil {
				s.flash("贴图失败：" + err.Error())
			} else {
				a.pinImage(img, image.Pt(at.X, at.Y), scale, project, "")
				s.flash("已贴图 · 白板保持打开")
			}
			s.refresh(nil)
		})
	}()
}
