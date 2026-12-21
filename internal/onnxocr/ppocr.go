package onnxocr

import (
	"image"
	"math"
	"sort"

	"golang.org/x/image/draw"
)

// detBox is an axis-aligned text region in original image pixel coordinates.
type detBox struct {
	X0, Y0, X1, Y1 float64
	Score          float64
}

var (
	imageNetMean = [3]float32{0.485, 0.456, 0.406}
	imageNetStd  = [3]float32{0.229, 0.224, 0.225}
)

// preprocessDet resizes img so its longest side <= maxSide and both width and
// height are multiples of 32, then converts to NCHW float32 RGB normalized
// with ImageNet mean/std (matching RapidOCR PP-OCRv4 det).
func preprocessDet(img image.Image, maxSide int) (data []float32, shape []int64, scaleX, scaleY float64) {
	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	ratio := 1.0
	if m := max(srcW, srcH); m > maxSide {
		ratio = float64(maxSide) / float64(m)
	}
	dstW := max(32, int(math.Round(float64(srcW)*ratio/32.0))*32)
	dstH := max(32, int(math.Round(float64(srcH)*ratio/32.0))*32)

	rgba := resizeRGBA(img, dstW, dstH)
	plane := dstW * dstH
	data = make([]float32, 3*plane)
	for y := 0; y < dstH; y++ {
		row := y * dstW
		pixRow := y * rgba.Stride
		for x := 0; x < dstW; x++ {
			off := pixRow + x*4
			// RapidOCR feeds BGR or RGB normalized; PP-OCRv4 det was trained on
			// BGR (OpenCV) with mean [0.485, 0.456, 0.406] / std [0.229, 0.224, 0.225].
			r := float32(rgba.Pix[off]) / 255.0
			g := float32(rgba.Pix[off+1]) / 255.0
			bl := float32(rgba.Pix[off+2]) / 255.0
			idx := row + x
			data[idx] = (bl - imageNetMean[0]) / imageNetStd[0]
			data[plane+idx] = (g - imageNetMean[1]) / imageNetStd[1]
			data[2*plane+idx] = (r - imageNetMean[2]) / imageNetStd[2]
		}
	}
	shape = []int64{1, 3, int64(dstH), int64(dstW)}
	scaleX = float64(srcW) / float64(dstW)
	scaleY = float64(srcH) / float64(dstH)
	return data, shape, scaleX, scaleY
}

// postprocessDB turns a DBNet probability map [1, 1, H, W] into unclipped text
// boxes in original image coordinates. Because desktop screenshots are axis-
// aligned, connected-component bounding boxes + DB unclip expansion (ratio 1.55)
// are fast, exact, and avoid heavy contour/polygon dependencies.
func postprocessDB(prob []float32, mapW, mapH int, srcW, srcH int, thresh, boxThresh, unclipRatio float64) []detBox {
	if mapW <= 0 || mapH <= 0 || len(prob) < mapW*mapH {
		return nil
	}
	scaleX := float64(srcW) / float64(mapW)
	scaleY := float64(srcH) / float64(mapH)

	visited := make([]uint8, mapW*mapH)
	queue := make([]int, 0, 256)
	var boxes []detBox

	for y := 0; y < mapH; y++ {
		row := y * mapW
		for x := 0; x < mapW; x++ {
			idx := row + x
			if visited[idx] != 0 || float64(prob[idx]) < thresh {
				continue
			}
			// BFS connected component.
			visited[idx] = 1
			queue = append(queue[:0], idx)
			minX, maxX := x, x
			minY, maxY := y, y
			count := 0
			for head := 0; head < len(queue); head++ {
				cur := queue[head]
				cx := cur % mapW
				cy := cur / mapW
				count++
				if cx < minX {
					minX = cx
				}
				if cx > maxX {
					maxX = cx
				}
				if cy < minY {
					minY = cy
				}
				if cy > maxY {
					maxY = cy
				}
				// 4-connected neighbors.
				if cx > 0 {
					ni := cur - 1
					if visited[ni] == 0 && float64(prob[ni]) >= thresh {
						visited[ni] = 1
						queue = append(queue, ni)
					}
				}
				if cx+1 < mapW {
					ni := cur + 1
					if visited[ni] == 0 && float64(prob[ni]) >= thresh {
						visited[ni] = 1
						queue = append(queue, ni)
					}
				}
				if cy > 0 {
					ni := cur - mapW
					if visited[ni] == 0 && float64(prob[ni]) >= thresh {
						visited[ni] = 1
						queue = append(queue, ni)
					}
				}
				if cy+1 < mapH {
					ni := cur + mapW
					if visited[ni] == 0 && float64(prob[ni]) >= thresh {
						visited[ni] = 1
						queue = append(queue, ni)
					}
				}
			}
			bw := maxX - minX + 1
			bh := maxY - minY + 1
			if count < 4 || bw < 3 || bh < 3 {
				continue
			}
			// Mean probability inside component bounding box (fast DB box score).
			var sum float64
			for py := minY; py <= maxY; py++ {
				off := py * mapW
				for px := minX; px <= maxX; px++ {
					sum += float64(prob[off+px])
				}
			}
			score := sum / float64(bw*bh)
			if score < boxThresh {
				continue
			}
			// DB unclip distance: d = area * unclip_ratio / perimeter.
			area := float64(bw * bh)
			perim := 2.0 * float64(bw+bh)
			d := area * unclipRatio / perim
			// Clamp horizontal expansion on narrow tall boxes to prevent adjacent
			// table columns from overlapping.
			dx := math.Min(d, float64(bh)*0.85)
			dy := math.Min(d, float64(bh)*0.75)

			x0 := math.Max(0, (float64(minX)-dx)*scaleX)
			y0 := math.Max(0, (float64(minY)-dy)*scaleY)
			x1 := math.Min(float64(srcW), (float64(maxX+1)+dx)*scaleX)
			y1 := math.Min(float64(srcH), (float64(maxY+1)+dy)*scaleY)
			if x1-x0 < 4 || y1-y0 < 4 {
				continue
			}
			boxes = append(boxes, detBox{X0: x0, Y0: y0, X1: x1, Y1: y1, Score: score})
		}
	}

	// Sort reading order: top-to-bottom, left-to-right within same line band.
	sort.Slice(boxes, func(i, j int) bool {
		hi := boxes[i].Y1 - boxes[i].Y0
		hj := boxes[j].Y1 - boxes[j].Y0
		if math.Abs(boxes[i].Y0-boxes[j].Y0) > math.Min(hi, hj)*0.5 {
			return boxes[i].Y0 < boxes[j].Y0
		}
		return boxes[i].X0 < boxes[j].X0
	})
	return boxes
}

// recTargetWidth returns the PP-OCRv4 recognition input width for box at targetH=48.
func recTargetWidth(img image.Image, box detBox) (x0, y0, x1, y1, targetW int) {
	b := img.Bounds()
	x0 = max(b.Min.X, b.Min.X+int(math.Floor(box.X0)))
	y0 = max(b.Min.Y, b.Min.Y+int(math.Floor(box.Y0)))
	x1 = min(b.Max.X, b.Min.X+int(math.Ceil(box.X1)))
	y1 = min(b.Max.Y, b.Min.Y+int(math.Ceil(box.Y1)))
	cw, ch := x1-x0, y1-y0
	if cw <= 0 || ch <= 0 {
		return 0, 0, 0, 0, 0
	}
	const targetH = 48
	targetW = int(math.Ceil(float64(cw) * float64(targetH) / float64(ch)))
	targetW = max(16, min(1600, targetW))
	return x0, y0, x1, y1, targetW
}

// preprocessRec crops one text box from img, resizes height to 48 preserving
// aspect ratio (clamped to [16, 1600]), and normalizes BGR pixels to [-1, 1]
// matching PP-OCRv4 rec input [1, 3, 48, W].
func preprocessRec(img image.Image, box detBox) ([]float32, []int64) {
	x0, y0, x1, y1, targetW := recTargetWidth(img, box)
	if targetW == 0 {
		return nil, nil
	}
	const targetH = 48
	crop := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.CatmullRom.Scale(crop, crop.Bounds(), img, image.Rect(x0, y0, x1, y1), draw.Src, nil)

	plane := targetW * targetH
	data := make([]float32, 3*plane)
	fillRecTensor(data, crop, targetW, targetW, targetH)
	return data, []int64{1, 3, targetH, int64(targetW)}
}

// preprocessRecBatch packs multiple text boxes into a single [B, 3, 48, maxW]
// NCHW float32 tensor, right-padding narrower crops with 0.0 (mid-gray in
// [-1, 1] normalized space, matching RapidOCR's batch padding).
func preprocessRecBatch(img image.Image, boxes []detBox, maxW int) ([]float32, []int64) {
	const targetH = 48
	batchSize := len(boxes)
	if batchSize == 0 || maxW <= 0 {
		return nil, nil
	}
	sampleStride := 3 * targetH * maxW
	data := make([]float32, batchSize*sampleStride)
	crop := image.NewRGBA(image.Rect(0, 0, maxW, targetH))
	for bi, box := range boxes {
		x0, y0, x1, y1, targetW := recTargetWidth(img, box)
		if targetW == 0 {
			continue
		}
		if targetW > maxW {
			targetW = maxW
		}
		sub := crop.SubImage(image.Rect(0, 0, targetW, targetH)).(*image.RGBA)
		draw.CatmullRom.Scale(sub, sub.Bounds(), img, image.Rect(x0, y0, x1, y1), draw.Src, nil)
		fillRecTensor(data[bi*sampleStride:(bi+1)*sampleStride], sub, targetW, maxW, targetH)
	}
	return data, []int64{int64(batchSize), 3, targetH, int64(maxW)}
}

func fillRecTensor(dst []float32, crop *image.RGBA, cropW, tensorW, targetH int) {
	plane := tensorW * targetH
	for y := 0; y < targetH; y++ {
		row := y * tensorW
		pixRow := y * crop.Stride
		for x := 0; x < cropW; x++ {
			off := pixRow + x*4
			r := (float32(crop.Pix[off])/255.0 - 0.5) / 0.5
			g := (float32(crop.Pix[off+1])/255.0 - 0.5) / 0.5
			bl := (float32(crop.Pix[off+2])/255.0 - 0.5) / 0.5
			idx := row + x
			dst[idx] = bl
			dst[plane+idx] = g
			dst[2*plane+idx] = r
		}
	}
}

// decodeCTC performs greedy CTC decoding over logits/probabilities of shape
// [1, T, C]. Index 0 is the CTC blank token; charset maps indices [1..C-1].
func decodeCTC(data []float32, steps, classes int, charset []string) (string, float32) {
	if steps <= 0 || classes <= 1 || len(data) < steps*classes {
		return "", 0
	}
	var out []byte
	prev := -1
	var confSum float32
	confCount := 0
	for t := 0; t < steps; t++ {
		row := data[t*classes : (t+1)*classes]
		bestIdx := 0
		bestVal := row[0]
		for c := 1; c < classes; c++ {
			if row[c] > bestVal {
				bestVal = row[c]
				bestIdx = c
			}
		}
		if bestIdx != 0 && bestIdx != prev {
			if bestIdx < len(charset) {
				out = append(out, charset[bestIdx]...)
				confSum += bestVal
				confCount++
			}
		}
		prev = bestIdx
	}
	if confCount == 0 {
		return "", 0
	}
	return string(out), confSum / float32(confCount)
}

func resizeRGBA(img image.Image, dstW, dstH int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.BiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}
