package app

import (
	"errors"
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
	"pinweld/internal/ocr"
)

var privateText = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}|(?:^|[^0-9a-z])(?:1[3-9]\d[ -]?\d{4}[ -]?\d{4}|(?:0\d{2,3}[ -]|\+\d{1,3}[ .-])\d[\d .-]{5,}\d|\d{3}[ .-]\d{3}[ .-]\d{4}|\d{17}[0-9x])(?:[^0-9a-z]|$)`)

// numberRun finds a number written in groups: digits with spaces, hyphens,
// dots or brackets between them, an optional leading + for a country code, and
// an optional trailing X/x for Chinese resident ID numbers. Slashes are
// excluded so dates like 05/12/2026 are not merged into phone numbers.
var numberRun = regexp.MustCompile(`\+?\(?\d[\d \-.()]{4,}[\dXx]`)

func sensitiveText(text string) bool {
	text = norm.NFKC.String(text)
	if privateText.MatchString(text) {
		return true
	}
	for _, match := range numberRun.FindAllStringIndex(text, -1) {
		if !validNumberBoundary(text, match[0], match[1]) {
			continue
		}
		if numberSensitive(text[match[0]:match[1]]) {
			return true
		}
	}
	return false
}

// validNumberBoundary rejects matches embedded inside longer alphanumeric
// identifiers (e.g. "ID138123456789" or "REF13800138000A").
func validNumberBoundary(text string, start, end int) bool {
	if start > 0 && isASCIIAlphaNum(text[start-1]) {
		return false
	}
	if end < len(text) && isASCIIAlphaNum(text[end]) {
		return false
	}
	return true
}

func isASCIIAlphaNum(value byte) bool {
	return isASCIIDigit(value) || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

// numberSensitive reports whether a joined run of digits is a phone, landline,
// bank card or Chinese resident ID number, however it was grouped.
func numberSensitive(raw string) bool {
	// Reject runs that bridge wide gaps (e.g. two table columns separated by
	// multiple spaces or unrelated punctuation), while still allowing double
	// spaces that OCR occasionally emits inside a single number.
	if hasWideGap(raw) {
		return false
	}
	digits := make([]byte, 0, len(raw))
	hasTrailX := false
	for index := range len(raw) {
		ch := raw[index]
		if isASCIIDigit(ch) {
			digits = append(digits, ch)
		} else if (ch == 'X' || ch == 'x') && index == len(raw)-1 {
			hasTrailX = true
		}
	}
	number := string(digits)
	if hasTrailX {
		// Only a Chinese 18-digit resident ID ends with X/x.
		return len(number) == 17 && chinaIDValid(number+"X")
	}
	if len(number) == 18 && chinaIDValid(number) {
		return true
	}
	// Reject date+time or version-like dot/hyphen runs unless they are clearly
	// phone/card structured.
	if looksLikeDateOrVersion(raw) {
		return false
	}
	if len(number) == 11 && number[0] == '1' && number[1] >= '3' && number[1] <= '9' {
		return true
	}
	if len(number) == 13 && strings.HasPrefix(number, "86") && number[2] == '1' && number[3] >= '3' && number[3] <= '9' {
		return true
	}
	if len(number) >= 10 && len(number) <= 12 && landlineShape(raw, number) {
		// A landline with an explicit 3-4 digit area code: 010-1234 5678,
		// (010) 8888 8888, 0755 12345678.
		return true
	}
	if len(number) >= 13 && len(number) <= 19 && luhnValid(number) {
		return true
	}
	return false
}

func hasWideGap(raw string) bool {
	seps := 0
	for index := range len(raw) {
		if isASCIIDigit(raw[index]) || raw[index] == 'X' || raw[index] == 'x' {
			seps = 0
			continue
		}
		seps++
		if seps > 3 {
			return true
		}
	}
	return false
}

var datePrefixPattern = regexp.MustCompile(`^(?:19|20)\d{2}[-.]\d{1,2}[-.]\d{1,2}\b`)

func looksLikeDateOrVersion(raw string) bool {
	if datePrefixPattern.MatchString(raw) {
		return true
	}
	// Dotted version-like tuples with >= 3 dots and short parts (e.g. IPv4).
	if strings.Count(raw, ".") == 3 && !strings.ContainsAny(raw, " -()") {
		parts := strings.Split(raw, ".")
		if len(parts) == 4 {
			ipv4 := true
			for _, part := range parts {
				if len(part) == 0 || len(part) > 3 {
					ipv4 = false
					break
				}
			}
			if ipv4 {
				return true
			}
		}
	}
	return false
}

// landlineShape checks whether raw starts with an explicit Chinese 3-4 digit
// area code (0xx or 0xxx) separated from the local subscriber number by '-',
// ' ', or ')', avoiding false positives on dotted dates or arbitrary 0-prefixed
// numbers joined across spaces.
func landlineShape(raw, digits string) bool {
	if len(digits) < 10 || len(digits) > 12 || digits[0] != '0' {
		return false
	}
	trimmed := strings.TrimPrefix(raw, "(")
	if len(trimmed) < 5 || trimmed[0] != '0' {
		return false
	}
	areaLen := 0
	for areaLen < len(trimmed) && isASCIIDigit(trimmed[areaLen]) {
		areaLen++
	}
	if areaLen != 3 && areaLen != 4 {
		return false
	}
	if areaLen >= len(trimmed) {
		return false
	}
	sep := trimmed[areaLen]
	if sep != '-' && sep != ' ' && sep != ')' {
		return false
	}
	// If opened with '(', require closing ')' right after the area code.
	if strings.HasPrefix(raw, "(") && sep != ')' {
		return false
	}
	return true
}

// chinaIDValid checks the ISO 7064:1983 MOD 11-2 checksum and plausible birth
// year/month/day of a Chinese 18-character resident identity number.
func chinaIDValid(id string) bool {
	if len(id) != 18 {
		return false
	}
	weights := [17]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	sum := 0
	for index, w := range weights {
		if !isASCIIDigit(id[index]) {
			return false
		}
		sum += int(id[index]-'0') * w
	}
	// Basic birth date sanity: year 1900..2099, month 01..12, day 01..31.
	year := (int(id[6]-'0')*10+int(id[7]-'0'))*100 + int(id[8]-'0')*10 + int(id[9]-'0')
	month := int(id[10]-'0')*10 + int(id[11]-'0')
	day := int(id[12]-'0')*10 + int(id[13]-'0')
	if year < 1900 || year > 2099 || month < 1 || month > 12 || day < 1 || day > 31 {
		return false
	}
	const checkTable = "10X98765432"
	expected := checkTable[sum%11]
	last := id[17]
	if last == 'x' {
		last = 'X'
	}
	return last == expected
}

// luhnValid reports whether the digits carry the check digit of a card
// number, which is what tells a bank card from a run of the same length.
func luhnValid(digits string) bool {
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
	return sum != 0 && sum%10 == 0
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
	s.flash("正在本机分析图片…（" + s.app.keys().keyHint("cancel") + " 取消）")
	s.refresh(nil)
	// The system builds its reading models the first time a picture is
	// analyzed, which can take longer than the wait a person is willing to
	// watch: the first answer says so instead of claiming a timeout.
	notice := time.AfterFunc(12*time.Second, func() {
		win.Update(func() {
			if view.win != win || s.ocrSequence != sequence || !s.blurBusy {
				return
			}
			s.flash("本机识别仍在进行 · 第一次使用要初始化系统模型（" + s.app.keys().keyHint("cancel") + " 取消）")
			s.refresh(nil)
		})
	})
	deadline := time.AfterFunc(2*time.Minute, func() {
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
		defer func() {
			notice.Stop()
			deadline.Stop()
		}()
		var marks []annot
		message := noEraseContentMessage()
		if privacy {
			message = noPrivacyContentMessage()
		}
		if img := job.render(); img != nil {
			result, err := ocr.AnalyzeContent(img, language, privacy)
			switch {
			case err != nil:
				if errors.Is(err, ocr.ErrUnavailable) && !ocr.SystemSupported() {
					message = "当前系统没有内置文字识别，请在设置 → 文字与表格识别下载高精度离线识别。"
				} else {
					message = "本机识别失败：" + err.Error()
				}
			case privacy:
				for _, bounds := range redactRegions(result, job.sel) {
					marks = append(marks, annot{tool: toolRedact, from: pt{X: bounds.X, Y: bounds.Y}, to: pt{X: bounds.maxX(), Y: bounds.maxY()}})
				}
				if len(marks) > 0 {
					message = fmt.Sprintf("已遮挡 %d 处 · 请检查遗漏，%s 补画 · 仅输出合成图", len(marks), s.app.keys().keyHint("redact"))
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
					message = fmt.Sprintf("已修复 %d 处 · %s 撤销", len(marks), s.app.keys().keyHint("undo"))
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

func noEraseContentMessage() string {
	targets := []string{"文字"}
	if ocr.BarcodeSupported() {
		targets = append(targets, "条码")
	}
	if ocr.ObjectSupported() {
		targets = append(targets, "物体")
	}
	return "没有检测到可擦除的内容：请框选要去除的" + joinChineseOr(targets) + "，或改用马赛克、模糊。"
}

func noPrivacyContentMessage() string {
	targets := []string{"号码", "邮箱"}
	if ocr.FaceSupported() {
		targets = append(targets, "人脸")
	}
	if ocr.BarcodeSupported() {
		targets = append(targets, "条码")
	}
	return "未检测到受支持的隐私内容（" + strings.Join(targets, "、") + "），请人工检查后再分享。"
}

func joinChineseOr(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	default:
		return strings.Join(items[:len(items)-1], "、") + "或" + items[len(items)-1]
	}
}
