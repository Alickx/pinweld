package stitch

import (
	"errors"
	"image"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
)

const (
	MaxDimension = 16000
	maxPixels    = 40_000_000
	sampleCount  = 48
)

var (
	ErrSize    = errors.New("采集区域的像素尺寸不一致或过小")
	ErrOverlap = errors.New("无法可靠拼接：请退回上一帧，再沿同一方向慢滚，每次至少保留约 1/3 重叠")
	ErrLimit   = errors.New("已达长图尺寸上限，可以完成并输出已拼接部分")
)

type Builder struct {
	horizontal bool
	size       image.Point
	last       *image.RGBA
	lines      []scanline
	strips     []*image.RGBA
	head, tail int
	length     int
}

func New(horizontal bool) *Builder { return &Builder{horizontal: horizontal} }

func (builder *Builder) Frames() int {
	if builder.last == nil {
		return 0
	}
	return max(1, len(builder.strips))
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
	head, tail := builder.head, builder.tail
	if len(builder.strips) == 0 {
		head, tail = stationaryEdges(builder.lines, lines)
	}
	shift, score := displacement(builder.lines, lines, head, tail)
	if shift == 0 {
		return false, ErrOverlap
	}
	if reverse, reverseScore := displacement(lines, builder.lines, head, tail); reverse != 0 && reverseScore >= score-0.025 {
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
	end := len(lines) - tail
	if len(builder.strips) == 0 {
		builder.strips = append(builder.strips, builder.slice(builder.last, 0, end))
	}
	builder.strips = append(builder.strips, builder.slice(frame, end-shift, end))
	builder.head, builder.tail = head, tail
	builder.last, builder.lines, builder.length = frame, lines, length
	return true, nil
}

func (builder *Builder) slice(src *image.RGBA, start, end int) *image.RGBA {
	rect := src.Bounds()
	if builder.horizontal {
		rect.Min.X, rect.Max.X = rect.Min.X+start, rect.Min.X+end
	} else {
		rect.Min.Y, rect.Max.Y = rect.Min.Y+start, rect.Min.Y+end
	}
	out := image.NewRGBA(image.Rectangle{Max: rect.Size()})
	draw.Draw(out, out.Bounds(), src, rect.Min, draw.Src)
	return out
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
	strips := builder.strips
	if len(strips) == 0 {
		strips = []*image.RGBA{builder.last}
	} else if builder.tail > 0 {
		strips = append(strips, builder.slice(builder.last, len(builder.lines)-builder.tail, len(builder.lines)))
	}
	scaled := func(value int) int { return int(math.Round(float64(value) * scale)) }
	out := image.NewRGBA(image.Rect(0, 0, max(1, scaled(size.X)), max(1, scaled(size.Y))))
	offset := 0
	for _, strip := range strips {
		dst := out.Bounds()
		if builder.horizontal {
			dst.Min.X, dst.Max.X = scaled(offset), scaled(offset+strip.Bounds().Dx())
			offset += strip.Bounds().Dx()
		} else {
			dst.Min.Y, dst.Max.Y = scaled(offset), scaled(offset+strip.Bounds().Dy())
			offset += strip.Bounds().Dy()
		}
		if scale == 1 {
			draw.Draw(out, dst, strip, strip.Bounds().Min, draw.Src)
		} else if !dst.Empty() {
			xdraw.ApproxBiLinear.Scale(out, dst, strip, strip.Bounds(), draw.Src, nil)
		}
	}
	return out
}

type scanline struct {
	pixels [sampleCount][3]byte
	ink    bool
}

func scan(img *image.RGBA, horizontal bool) []scanline {
	length, cross := img.Bounds().Dy(), img.Bounds().Dx()
	if horizontal {
		length, cross = cross, length
	}
	lines := make([]scanline, length)
	margin := cross / 24
	for index := range lines {
		line := &lines[index]
		for sample := range line.pixels {
			across := margin + sample*(cross-2*margin-1)/(sampleCount-1)
			point := image.Pt(across, index)
			if horizontal {
				point.X, point.Y = point.Y, point.X
			}
			point = point.Add(img.Bounds().Min)
			at := img.PixOffset(point.X, point.Y)
			copy(line.pixels[sample][:], img.Pix[at:at+3])
			line.ink = line.ink || !closeColor(line.pixels[sample], line.pixels[0])
		}
	}
	for index := 1; index < len(lines); index++ {
		if !closeLine(&lines[index-1], &lines[index]) {
			lines[index].ink, lines[index-1].ink = true, true
		}
	}
	return lines
}

func closeColor(first, second [3]byte) bool {
	for index := range first {
		if diff := int(first[index]) - int(second[index]); diff < -9 || diff > 9 {
			return false
		}
	}
	return true
}

func closeLine(first, second *scanline) bool {
	if first.pixels == second.pixels {
		return true
	}
	var mismatches int
	for index := range first.pixels {
		if !closeColor(first.pixels[index], second.pixels[index]) {
			mismatches++
			if mismatches > sampleCount/20 {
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

func displacement(first, second []scanline, head, tail int) (int, float64) {
	end := len(first) - tail
	minimum := max(20, (end-head)/3)
	scores := make([]float64, max(end-head-minimum+1, 0))
	best, score := 0, 0.0
	for shift := 1; shift < len(scores); shift++ {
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
			if same || closeLine(prev, next) {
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
		value := 0.65*float64(aligned)/float64(detail) + 0.2*float64(matching)/float64(overlap) + 0.15*float64(exact)/float64(overlap)
		scores[shift] = value
		if value > score {
			best, score = shift, value
		}
	}
	for shift, value := range scores {
		if (shift < best-1 || shift > best+1) && value > 0 && score-value < 0.025 {
			return 0, 0
		}
	}
	return best, score
}
