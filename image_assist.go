package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/unicode/norm"
	"snipaste/internal/ocr"
)

var privateText = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}|(?:^|\D)(?:1[3-9]\d[ -]?\d{4}[ -]?\d{4}|(?:0\d{2,3}[ -]|\+\d{1,3}[ .-])\d[\d .-]{5,}\d|\d{3}[ .-]\d{3}[ .-]\d{4}|\d{17}[0-9x])(?:\D|$)`)
var paymentNumber = regexp.MustCompile(`\d(?:[ -]?\d){12,18}`)

func sensitiveText(text string) bool {
	text = norm.NFKC.String(text)
	if privateText.MatchString(text) {
		return true
	}
	for _, match := range paymentNumber.FindAllStringIndex(text, -1) {
		if match[0] > 0 && isASCIIDigit(text[match[0]-1]) || match[1] < len(text) && isASCIIDigit(text[match[1]]) {
			continue
		}
		digits := strings.NewReplacer(" ", "", "-", "").Replace(text[match[0]:match[1]])
		sum := 0
		for index := range len(digits) {
			value := int(digits[index] - '0')
			if (len(digits)-index)%2 == 0 {
				value *= 2
				if value > 9 {
					value -= 9
				}
			}
			sum += value
		}
		if sum != 0 && sum%10 == 0 {
			return true
		}
	}
	return false
}

func isASCIIDigit(value byte) bool { return value >= '0' && value <= '9' }

func regionBox(region ocr.Region, selection box) box {
	return box{X: selection.X + selection.W*region.X, Y: selection.Y + selection.H*region.Y,
		W: selection.W * region.Width, H: selection.H * region.Height}.intersected(selection)
}

func redactRegions(result ocr.Result, selection box) []box {
	var regions []box
	add := func(region ocr.Region, padding float32) {
		if bounds := regionBox(region, selection); !bounds.empty() {
			regions = append(regions, bounds.grow(max(4, min(bounds.W, bounds.H)*padding)).intersected(selection))
		}
	}
	for _, region := range result.Regions {
		if sensitiveText(region.Text) {
			add(region, 0.2)
		}
	}
	for _, region := range result.CodeRegions {
		add(region, 0.08)
	}
	for _, region := range result.Faces {
		add(region, 0.15)
	}
	return regions
}

func repairRegions(result ocr.Result, selection box, target annot) []box {
	focus := boxBetween(target.from, target.to)
	click := focus.W < 3 || focus.H < 3
	var regions []box
	collect := func(found []ocr.Region, pad float32) {
		for _, region := range found {
			bounds := regionBox(region, selection)
			if bounds.empty() {
				continue
			}
			if click && bounds.grow(3).contains(target.from) || !click && focus.contains(bounds.center()) {
				regions = append(regions, bounds.grow(pad).intersected(selection))
			}
		}
	}
	collect(result.Regions, 3)
	collect(result.CodeRegions, 4)
	if len(regions) == 0 {
		collect(result.Objects, 3)
	}
	return regions
}

func pixelRegion(region, selection box, bounds image.Rectangle) image.Rectangle {
	sx, sy := float64(bounds.Dx())/float64(selection.W), float64(bounds.Dy())/float64(selection.H)
	return image.Rect(
		bounds.Min.X+int(math.Floor(float64(region.X-selection.X)*sx)),
		bounds.Min.Y+int(math.Floor(float64(region.Y-selection.Y)*sy)),
		bounds.Min.X+int(math.Ceil(float64(region.maxX()-selection.X)*sx)),
		bounds.Min.Y+int(math.Ceil(float64(region.maxY()-selection.Y)*sy)),
	).Intersect(bounds)
}

func repairMarks(source *image.RGBA, selection box, regions []box) []annot {
	var areas []image.Rectangle
	for _, region := range regions {
		area := pixelRegion(region, selection, source.Bounds())
		if area.Empty() {
			continue
		}
		for index := 0; index < len(areas); {
			if !area.Inset(-2).Overlaps(areas[index]) {
				index++
				continue
			}
			area = area.Union(areas[index])
			areas = slices.Delete(areas, index, index+1)
			index = 0
		}
		areas = append(areas, area)
	}
	var marks []annot
	budget := 6_000_000
	sx, sy := selection.W/float32(source.Rect.Dx()), selection.H/float32(source.Rect.Dy())
	for _, area := range areas {
		size := area.Dx() * area.Dy()
		if size > budget {
			continue
		}
		budget -= size
		patch := reconstructBackground(source, area)
		if patch == nil {
			continue
		}
		point := func(p image.Point) pt {
			return pt{X: selection.X + float32(p.X-source.Rect.Min.X)*sx, Y: selection.Y + float32(p.Y-source.Rect.Min.Y)*sy}
		}
		marks = append(marks, annot{tool: toolRepair, from: point(area.Min), to: point(area.Max), data: (mosaicMark{}).withPixels(patch, false)})
	}
	return marks
}

func reconstructBackground(source *image.RGBA, area image.Rectangle) *image.RGBA {
	width, height := area.Dx(), area.Dy()
	rows, cols := make([][2]color.RGBA, height), make([][2]color.RGBA, width)
	var total [3]int
	var count int
	read := func(x, y int) color.RGBA {
		pixel := source.RGBAAt(x, y)
		if pixel.A == 255 {
			total[0] += int(pixel.R)
			total[1] += int(pixel.G)
			total[2] += int(pixel.B)
			count++
		}
		return pixel
	}
	for row := range rows {
		rows[row] = [2]color.RGBA{read(area.Min.X-1, area.Min.Y+row), read(area.Max.X, area.Min.Y+row)}
	}
	for col := range cols {
		cols[col] = [2]color.RGBA{read(area.Min.X+col, area.Min.Y-1), read(area.Min.X+col, area.Max.Y)}
	}
	if count == 0 {
		return nil
	}
	fallback := color.RGBA{R: uint8(total[0] / count), G: uint8(total[1] / count), B: uint8(total[2] / count), A: 255}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for row := range rows {
		for col := range cols {
			var sum [3]float64
			var weights float64
			neighbors := [4]color.RGBA{rows[row][0], rows[row][1], cols[col][0], cols[col][1]}
			distances := [4]int{col + 1, width - col, row + 1, height - row}
			for index, pixel := range neighbors {
				if pixel.A != 255 {
					continue
				}
				weight := 1 / float64(distances[index])
				sum[0] += float64(pixel.R) * weight
				sum[1] += float64(pixel.G) * weight
				sum[2] += float64(pixel.B) * weight
				weights += weight
			}
			pixel := fallback
			if weights > 0 {
				pixel = color.RGBA{R: uint8(sum[0]/weights + 0.5), G: uint8(sum[1]/weights + 0.5), B: uint8(sum[2]/weights + 0.5), A: 255}
			}
			out.SetRGBA(col, row, pixel)
		}
	}
	return out
}

func paintRepair(mark annot, painter *ui.Painter, ox, oy float32) {
	if mark.mosaic().bitmap != nil {
		paintMosaic(mark, painter, ox, oy)
		return
	}
	painter.StrokeDashed(boxBetween(mark.from, mark.to).shifted(-ox, -oy).rect(), accent, 0, 1.5)
}

func paintRedaction(mark annot, painter *ui.Painter, ox, oy float32) {
	painter.Fill(boxBetween(mark.from, mark.to).shifted(-ox, -oy).rect(), ui.RGB(0, 0, 0), 0)
}

func hasRedaction(marks []annot) bool {
	return slices.ContainsFunc(marks, func(mark annot) bool { return mark.tool == toolRedact })
}

func applyRedactions(img *image.RGBA, selection box, marks []annot) {
	for _, mark := range marks {
		if mark.tool == toolRedact {
			bounds := pixelRegion(boxBetween(mark.from, mark.to), selection, img.Bounds())
			draw.Draw(img, bounds, image.Black, image.Point{}, draw.Src)
		}
	}
}

func (s *session) assistImage(target *annot) {
	job, view := s.renderJob(), s.active
	if view == nil {
		view = s.toolbarHost()
	}
	if job == nil || view == nil || view.win == nil || s.mode != modeIdle || s.replay != nil {
		return
	}
	win, language, privacy := view.win, s.app.ocrLanguage, target == nil
	if privacy {
		job.rounded = false
	}
	s.ocrSequence++
	sequence := s.ocrSequence
	s.blurBusy = true
	s.flash("正在本机分析图片…")
	s.refresh(nil)
	deadline := time.AfterFunc(20*time.Second, func() {
		win.Update(func() {
			if view.win != win || s.ocrSequence != sequence {
				return
			}
			s.ocrSequence++
			s.blurBusy = false
			s.flash("本机识别超时，未改动画面。")
			view.focus.Focus()
			s.refresh(nil)
		})
	})
	go func() {
		defer deadline.Stop()
		var marks []annot
		message := "没有检测到可擦除的内容，或附近没有可用于补绘的背景。"
		if privacy {
			message = "未检测到受支持的隐私内容，请人工检查后再分享。"
		}
		if img := job.render(); img != nil {
			result, err := ocr.AnalyzeContent(img, language, privacy)
			switch {
			case err != nil:
				message = "本机识别失败：" + err.Error()
			case privacy:
				for _, bounds := range redactRegions(result, job.sel) {
					marks = append(marks, annot{tool: toolRedact, from: pt{X: bounds.X, Y: bounds.Y}, to: pt{X: bounds.maxX(), Y: bounds.maxY()}})
				}
				if len(marks) > 0 {
					message = fmt.Sprintf("已遮挡 %d 处 · 请检查遗漏，⇧R 补画 · 仅输出合成图", len(marks))
				}
			default:
				regions := repairRegions(result, job.sel, *target)
				if len(regions) == 0 {
					objects, err := ocr.DetectObjects(img)
					if err == nil {
						regions = repairRegions(ocr.Result{Objects: objects}, job.sel, *target)
					}
				}
				if len(regions) <= 128 {
					marks = repairMarks(img, job.sel, regions)
				}
				if len(marks) > 0 {
					message = fmt.Sprintf("补绘 %d 个区域 · %s 撤销", len(marks), s.app.keys().keyHint("undo"))
				} else if len(regions) > 128 {
					message = "识别区域过多，请缩小擦除范围。"
				}
			}
		}
		win.Update(func() {
			if view.win != win || s.ocrSequence != sequence {
				return
			}
			s.ocrSequence++
			s.blurBusy = false
			if len(marks) > 0 {
				s.annots.change(append(slices.Clone(s.annots.list), marks...))
				if privacy {
					s.useTool(toolRedact)
				}
			}
			s.flash(message)
			view.focus.Focus()
			s.refresh(nil)
		})
	}()
}
