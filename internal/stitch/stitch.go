package stitch

import (
	"errors"
	"image"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
)

const (
	MaxDimension    = 16000
	maxPixels       = 40_000_000
	sampleCount     = 48
	previewCacheCap = 650
)

var (
	ErrSize    = errors.New("采集区域的像素尺寸不一致或过小")
	ErrOverlap = errors.New("采集画面没有可靠的重叠")
	ErrLimit   = errors.New("已达长图尺寸上限，可以完成并输出已拼接部分")
)

type Builder struct {
	horizontal    bool
	size          image.Point
	last          *image.RGBA
	lines         []scanline
	strips        []*image.RGBA
	previewStrips []*image.RGBA // pre-downscaled strips (cross-axis <= previewCacheCap) for fast live previews
	pending       int           // first uncommitted scanline of last
	length        int
}

func New(horizontal bool) *Builder { return &Builder{horizontal: horizontal} }

func (builder *Builder) Frames() int {
	if builder.last == nil {
		return 0
	}
	return len(builder.strips) + 1
}

func (builder *Builder) Size() image.Point {
	if builder.horizontal {
		return image.Pt(builder.length, builder.size.Y)
	}
	return image.Pt(builder.size.X, builder.length)
}

func (builder *Builder) Add(frame *image.RGBA) (bool, error) {
	if frame == nil || frame.Bounds().Dx() < 40 || frame.Bounds().Dy() < 40 {
		return false, ErrSize
	}
	size := frame.Bounds().Size()
	if size.X > MaxDimension || size.Y > MaxDimension || int64(size.X)*int64(size.Y) > maxPixels {
		return false, ErrLimit
	}
	if builder.last != nil && size != builder.size {
		return false, ErrSize
	}
	lines := scan(frame, builder.horizontal)
	if builder.last == nil {
		builder.last, builder.lines, builder.size, builder.length = frame, lines, size, len(lines)
		return true, nil
	}
	stationary := true
	for index := range lines {
		if builder.lines[index].pixels != lines[index].pixels {
			stationary = false
			break
		}
	}
	if stationary {
		return false, nil
	}
	shift, head, tail := match(builder.lines, lines, sampleCount)
	if shift == 0 {
		// Browser sidebars and fixed panels stay at the same screen position.
		// Exclude their samples from alignment, not from the exported image.
		if first, second, count := movingLines(builder.lines, lines); count != 0 {
			shift, head, tail = match(first, second, count)
		}
	}
	if shift == 0 {
		return false, ErrOverlap
	}
	length := builder.length + shift
	cross := size.X
	if builder.horizontal {
		cross = size.Y
	}
	if length > MaxDimension || int64(length)*int64(cross) > maxPixels {
		return false, ErrLimit
	}
	// Join inside verified overlap, not at the viewport edge. The previous
	// viewport's trailing pixels may already contain a floating banner that
	// was absent from the first frame. Leave them provisional until now.
	end := len(lines) - tail
	cut := max(builder.pending+1, (head+shift+end)/2)
	if cut > end {
		return false, ErrOverlap
	}
	r := builder.stripRect(builder.last, builder.pending, cut)
	strip := image.NewRGBA(image.Rectangle{Max: r.Size()})
	draw.Draw(strip, strip.Bounds(), builder.last, r.Min, draw.Src)
	builder.strips = append(builder.strips, strip)
	builder.previewStrips = append(builder.previewStrips, builder.downscalePreviewStrip(strip))
	builder.pending = cut - shift
	builder.last, builder.lines, builder.length = frame, lines, length
	return true, nil
}

func (builder *Builder) downscalePreviewStrip(strip *image.RGBA) *image.RGBA {
	sz := strip.Bounds().Size()
	cross := sz.X
	if builder.horizontal {
		cross = sz.Y
	}
	if cross <= previewCacheCap {
		return strip
	}
	scale := float64(previewCacheCap) / float64(cross)
	w := max(1, int(math.Round(float64(sz.X)*scale)))
	h := max(1, int(math.Round(float64(sz.Y)*scale)))
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.ApproxBiLinear.Scale(small, small.Bounds(), strip, strip.Bounds(), draw.Src, nil)
	return small
}

func match(first, second []scanline, samples int) (shift, head, tail int) {
	head, tail = stationaryEdges(first, second)
	tolerance := samples / 20
	if shift = forwardDisplacement(first, second, head, tail, tolerance); shift != 0 {
		return shift, head, tail
	}
	if head+tail > 0 {
		// Blank margins can look fixed while the page is moving.
		if shift = forwardDisplacement(first, second, 0, 0, tolerance); shift != 0 {
			return shift, 0, 0
		}
	}
	// A bar that slides in, or is translucent, need not have any identical
	// edge rows. Check the content away from each edge independently, using
	// the same uniqueness and reverse-motion checks as the full viewport.
	inset := len(first) / 4
	var belowHeader, aboveFooter int
	if head < inset {
		belowHeader = forwardDisplacement(first, second, inset, tail, tolerance)
	}
	if tail < inset {
		aboveFooter = forwardDisplacement(first, second, head, inset, tolerance)
	}
	switch {
	case belowHeader != 0 && aboveFooter != 0:
		if belowHeader == aboveFooter {
			return belowHeader, inset, inset
		}
	case belowHeader != 0:
		return belowHeader, inset, tail
	case aboveFooter != 0:
		return aboveFooter, head, inset
	}
	return 0, 0, 0
}

func (builder *Builder) stripRect(src *image.RGBA, start, end int) image.Rectangle {
	rect := src.Bounds()
	if builder.horizontal {
		rect.Min.X, rect.Max.X = rect.Min.X+start, rect.Min.X+end
	} else {
		rect.Min.Y, rect.Max.Y = rect.Min.Y+start, rect.Min.Y+end
	}
	return rect
}

func (builder *Builder) Image(maxSide int) *image.RGBA {
	if builder.last == nil {
		return nil
	}
	size := builder.Size()
	scale := 1.0
	if maxSide > 0 {
		scale = min(scale, float64(maxSide)/float64(max(size.X, size.Y)))
	}
	usePreviewCache := maxSide > 0 && maxSide <= previewCacheCap && len(builder.previewStrips) == len(builder.strips)
	scaled := func(value int) int { return int(math.Round(float64(value) * scale)) }
	out := image.NewRGBA(image.Rect(0, 0, max(1, scaled(size.X)), max(1, scaled(size.Y))))
	offset := 0
	for index := 0; index <= len(builder.strips); index++ {
		var strip *image.RGBA
		var src image.Rectangle
		var advance int
		if index < len(builder.strips) {
			full := builder.strips[index]
			if builder.horizontal {
				advance = full.Bounds().Dx()
			} else {
				advance = full.Bounds().Dy()
			}
			if usePreviewCache {
				strip = builder.previewStrips[index]
			} else {
				strip = full
			}
			src = strip.Bounds()
		} else {
			strip = builder.last
			src = builder.stripRect(strip, builder.pending, len(builder.lines))
			if builder.horizontal {
				advance = src.Dx()
			} else {
				advance = src.Dy()
			}
		}
		dst := out.Bounds()
		if builder.horizontal {
			dst.Min.X, dst.Max.X = scaled(offset), scaled(offset+advance)
			offset += advance
		} else {
			dst.Min.Y, dst.Max.Y = scaled(offset), scaled(offset+advance)
			offset += advance
		}
		if scale == 1 {
			draw.Draw(out, dst, strip, src.Min, draw.Src)
		} else if !dst.Empty() {
			xdraw.ApproxBiLinear.Scale(out, dst, strip, src, draw.Src, nil)
		}
	}
	return out
}

type scanline struct {
	pixels [sampleCount][3]byte
	ink    bool
}

func scan(img *image.RGBA, horizontal bool) []scanline {
	b := img.Bounds()
	length, cross := b.Dy(), b.Dx()
	if horizontal {
		length, cross = cross, length
	}
	lines := make([]scanline, length)
	margin := cross / 24
	var samplePos [sampleCount]int
	for sample := range sampleCount {
		samplePos[sample] = margin + sample*(cross-2*margin-1)/(sampleCount-1)
	}
	pix := img.Pix
	stride := img.Stride
	if !horizontal {
		for y := 0; y < length; y++ {
			line := &lines[y]
			rowOff := y * stride
			for sample, x := range samplePos {
				at := rowOff + x*4
				p := [3]byte{pix[at], pix[at+1], pix[at+2]}
				line.pixels[sample] = p
				line.ink = line.ink || !closeColor(p, line.pixels[0])
			}
		}
	} else {
		for x := 0; x < length; x++ {
			line := &lines[x]
			xOff := x * 4
			for sample, y := range samplePos {
				at := y*stride + xOff
				p := [3]byte{pix[at], pix[at+1], pix[at+2]}
				line.pixels[sample] = p
				line.ink = line.ink || !closeColor(p, line.pixels[0])
			}
		}
	}
	markAdjacentInk(lines, sampleCount/20)
	return lines
}

// movingLines projects a pair onto cross-axis samples whose colors actually
// change at a fixed screen position. Recompute detail after projection so
// lines with only sidebar detail cannot vote for a displacement.
func movingLines(first, second []scanline) ([]scanline, []scanline, int) {
	var moving [sampleCount]int
	count := 0
	for sample := range sampleCount {
		for at := range first {
			if !closeColor(first[at].pixels[sample], second[at].pixels[sample]) {
				moving[count] = sample
				count++
				break
			}
		}
	}
	if count < 3 || count == sampleCount {
		return nil, nil, 0
	}
	storage := make([]scanline, 2*len(first))
	a, b := storage[:len(first):len(first)], storage[len(first):]
	projectLines(a, first, moving[:count])
	projectLines(b, second, moving[:count])
	return a, b, count
}

func projectLines(dst, src []scanline, samples []int) {
	for at := range dst {
		line := &dst[at]
		anchor := src[at].pixels[samples[0]]
		for index, sample := range samples {
			pixel := src[at].pixels[sample]
			line.pixels[index] = pixel
			line.ink = line.ink || !closeColor(pixel, anchor)
		}
	}
	markAdjacentInk(dst, len(samples)/20)
}

func markAdjacentInk(lines []scanline, tolerance int) {
	for index := 1; index < len(lines); index++ {
		if !closeLine(&lines[index-1], &lines[index], tolerance) {
			lines[index].ink, lines[index-1].ink = true, true
		}
	}
}

func closeColor(first, second [3]byte) bool {
	for index := range first {
		if diff := int(first[index]) - int(second[index]); diff < -9 || diff > 9 {
			return false
		}
	}
	return true
}

func closeLine(first, second *scanline, tolerance int) bool {
	if first.pixels == second.pixels {
		return true
	}
	var mismatches int
	for index := range first.pixels {
		if !closeColor(first.pixels[index], second.pixels[index]) {
			mismatches++
			if mismatches > tolerance {
				return false
			}
		}
	}
	return true
}

func stationaryEdges(first, second []scanline) (head, tail int) {
	limit := len(first) / 4
	for head < limit && first[head].pixels == second[head].pixels {
		head++
	}
	for tail < limit && first[len(first)-1-tail].pixels == second[len(second)-1-tail].pixels {
		tail++
	}
	if head < 3 {
		head = 0
	}
	if tail < 3 {
		tail = 0
	}
	return head, tail
}

type alignment struct {
	shift, detail int
	score         float64
}

func (a alignment) competesWith(best alignment) bool {
	// A short region of matching background can have a perfect score in
	// the wrong direction. Require it to explain comparable content.
	return a.shift != 0 && a.score >= best.score-0.025 && a.detail*4 >= best.detail*3
}

func forwardDisplacement(first, second []scanline, head, tail, tolerance int) int {
	forward, ambiguous := displacement(first, second, head, tail, tolerance)
	if forward.shift == 0 || ambiguous {
		return 0
	}
	if reverse, _ := displacement(second, first, head, tail, tolerance); reverse.competesWith(forward) {
		return 0
	}
	return forward.shift
}

func displacement(first, second []scanline, head, tail, tolerance int) (alignment, bool) {
	end := len(first) - tail
	maxShift := end - head - max(20, (end-head)/3)
	var candidates []alignment
	var best alignment
	for shift := 1; shift <= maxShift; shift++ {
		overlap := end - head - shift
		var exact, matching, detail, aligned int
		for at := head; at < end-shift; at++ {
			prev, next := &first[at+shift], &second[at]
			informative := prev.ink || next.ink
			if informative {
				detail++
			}
			same := prev.pixels == next.pixels
			if same {
				exact++
			}
			if same || closeLine(prev, next, tolerance) {
				matching++
				if informative {
					aligned++
				}
			}
			if at-head+1-matching > overlap/10 {
				break
			}
		}
		if matching*10 < overlap*9 || detail < 8 || aligned*100 < detail*86 {
			continue
		}
		score := 0.65*float64(aligned)/float64(detail) + 0.2*float64(matching)/float64(overlap) + 0.15*float64(exact)/float64(overlap)
		candidate := alignment{shift: shift, detail: aligned, score: score}
		candidates = append(candidates, candidate)
		if score > best.score || score == best.score && aligned > best.detail {
			best = candidate
		}
	}
	for _, candidate := range candidates {
		if (candidate.shift < best.shift-1 || candidate.shift > best.shift+1) && candidate.competesWith(best) {
			return best, true
		}
	}
	return best, false
}
