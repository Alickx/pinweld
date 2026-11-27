package onnxocr

import (
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"sync"

	"snipaste/internal/ocr"
	"snipaste/internal/ort"
)

// Pipeline holds live ONNX Runtime sessions for PP-OCRv4 det/rec and
// SLANet_plus table structure recognition.
type Pipeline struct {
	dir        string
	engine     *ort.Engine
	det        *ort.Session
	rec        *ort.Session
	table      *ort.Session
	recDict    []string
	slanetDict []string
	mu         sync.Mutex
}

var (
	defaultMu   sync.Mutex
	defaultPipe *Pipeline
)

// Open loads ONNX Runtime and the three models from dir.
func Open(dir string) (*Pipeline, error) {
	status := CheckStatus(dir)
	if !status.Ready {
		return nil, fmt.Errorf("onnxocr: missing assets in %s (%s)", dir, strings.Join(status.MissingAssets, ", "))
	}

	eng, err := ort.NewEngine(status.RuntimePath)
	if err != nil {
		return nil, err
	}
	det, err := eng.NewSession(filepath.Join(dir, detModelFile), 0)
	if err != nil {
		eng.Close()
		return nil, err
	}
	rec, err := eng.NewSession(filepath.Join(dir, recModelFile), 0)
	if err != nil {
		det.Close()
		eng.Close()
		return nil, err
	}
	table, err := eng.NewSession(filepath.Join(dir, tableModelFile), 0)
	if err != nil {
		rec.Close()
		det.Close()
		eng.Close()
		return nil, err
	}

	recMeta, ok := rec.CustomMetadata("character")
	if !ok || strings.TrimSpace(recMeta) == "" {
		table.Close()
		rec.Close()
		det.Close()
		eng.Close()
		return nil, errors.New("onnxocr: rec model missing embedded 'character' metadata")
	}
	recDict := buildRecDict(recMeta)

	tableMeta, ok := table.CustomMetadata("character")
	if !ok || strings.TrimSpace(tableMeta) == "" {
		table.Close()
		rec.Close()
		det.Close()
		eng.Close()
		return nil, errors.New("onnxocr: table model missing embedded 'character' metadata")
	}
	slanetDict := buildSLANetDict(tableMeta)

	return &Pipeline{
		dir:        dir,
		engine:     eng,
		det:        det,
		rec:        rec,
		table:      table,
		recDict:    recDict,
		slanetDict: slanetDict,
	}, nil
}

// buildRecDict converts RapidOCR's newline-separated character metadata into a
// 1-indexed CTC dictionary (index 0 = blank, trailing space token included).
func buildRecDict(rawMeta string) []string {
	lines := strings.Split(strings.ReplaceAll(rawMeta, "\r\n", "\n"), "\n")
	dict := make([]string, 1, len(lines)+3)
	dict[0] = "" // CTC blank
	for _, ch := range lines {
		if ch != "" {
			dict = append(dict, ch)
		}
	}
	// RapidOCR appends space twice if needed to match output class dimension.
	dict = append(dict, " ", " ")
	return dict
}

func (p *Pipeline) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.table != nil {
		p.table.Close()
		p.table = nil
	}
	if p.rec != nil {
		p.rec.Close()
		p.rec = nil
	}
	if p.det != nil {
		p.det.Close()
		p.det = nil
	}
	if p.engine != nil {
		p.engine.Close()
		p.engine = nil
	}
}

// Analyze runs PP-OCRv4 text detection + recognition, and runs SLANet_plus
// table structure inference whenever the image looks like a table (has enough
// text spans in multiple columns or a visual grid), returning an ocr.Result.
func (p *Pipeline) Analyze(img image.Image, _ string) (ocr.Result, error) {
	if img == nil || img.Bounds().Empty() {
		return ocr.Result{}, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.det == nil || p.rec == nil {
		return ocr.Result{}, errors.New("onnxocr: pipeline closed")
	}

	b := img.Bounds()
	srcW, srcH := b.Dx(), b.Dy()

	// 1. PP-OCRv4 text detection.
	detInput, detShape, _, _ := preprocessDet(img, 960)
	detOut, err := p.det.RunFloat32("", detShape, detInput)
	if err != nil || len(detOut) == 0 {
		return ocr.Result{}, fmt.Errorf("onnxocr: det inference: %w", err)
	}
	prob := detOut[0]
	if len(prob.Shape) < 4 {
		return ocr.Result{}, fmt.Errorf("onnxocr: unexpected det shape %v", prob.Shape)
	}
	mapH, mapW := int(prob.Shape[2]), int(prob.Shape[3])
	boxes := postprocessDB(prob.Data, mapW, mapH, srcW, srcH, 0.3, 0.5, 1.55)
	if len(boxes) == 0 {
		return ocr.Result{Engine: "onnx"}, nil
	}

	// 2. PP-OCRv4 text recognition for each detected box.
	spans := make([]ocrSpan, 0, len(boxes))
	regions := make([]ocr.Region, 0, len(boxes))
	for _, box := range boxes {
		recData, recShape := preprocessRec(img, box)
		if len(recData) == 0 {
			continue
		}
		recOut, rErr := p.rec.RunFloat32("", recShape, recData)
		if rErr != nil || len(recOut) == 0 || len(recOut[0].Shape) < 3 {
			continue
		}
		outT := recOut[0]
		steps := int(outT.Shape[1])
		classes := int(outT.Shape[2])
		text, score := decodeCTC(outT.Data, steps, classes, p.recDict)
		text = strings.TrimSpace(text)
		if text == "" || score < 0.35 {
			continue
		}
		spans = append(spans, ocrSpan{
			Text: text,
			X0:   box.X0, Y0: box.Y0, X1: box.X1, Y1: box.Y1,
		})
		regions = append(regions, ocr.Region{
			Text:   text,
			X:      float32(box.X0 / float64(srcW)),
			Y:      float32(box.Y0 / float64(srcH)),
			Width:  float32((box.X1 - box.X0) / float64(srcW)),
			Height: float32((box.Y1 - box.Y0) / float64(srcH)),
		})
	}
	if len(regions) == 0 {
		return ocr.Result{Engine: "onnx"}, nil
	}

	result := ocr.Result{
		Engine:  "onnx",
		Regions: regions,
	}

	// 3. SLANet_plus table structure recognition when enough spans exist for a
	// table (at least 4 spans) and the image isn't a tiny single-line crop.
	if p.table != nil && len(spans) >= 4 && srcW >= 64 && srcH >= 36 && looksTabular(spans) {
		slaIn, slaShape, maxSide := preprocessSLANet(img)
		slaOut, sErr := p.table.RunFloat32("", slaShape, slaIn)
		if sErr == nil && len(slaOut) >= 2 {
			locT, strucT := pickSLANetOutputs(slaOut)
			if locT != nil && strucT != nil {
				tokens, cellBoxes := decodeSLANet(locT.Data, locT.Shape, strucT.Data, strucT.Shape, p.slanetDict, maxSide)
				if st, ok := assembleSLANetTable(tokens, cellBoxes, spans); ok {
					// Preserve Excel A/B/C & 1/2/3 chrome detection metadata.
					st.ExcelChrome = detectExcelChromeOnStructured(st)
					result.StructuredTable = &st
					result.Table = st.Grid()
					result.Text = st.TSV()
					return result, nil
				}
			}
		}
	}

	// Non-table fallback: plain reading order text (internal/ocr will also run
	// buildTableWithImage on result.Regions if StructuredTable is nil).
	var lines []string
	for _, sp := range spans {
		lines = append(lines, sp.Text)
	}
	result.Text = strings.Join(lines, "\n")
	return result, nil
}

// pickSLANetOutputs identifies which of SLANet_plus's two outputs is the bbox
// locator [1, T, 8] (or [1, T, 4]) and which is the structure logits [1, T, V].
func pickSLANetOutputs(outputs []ort.TensorFloat32) (loc *ort.TensorFloat32, struc *ort.TensorFloat32) {
	for i := range outputs {
		s := outputs[i].Shape
		if len(s) != 3 {
			continue
		}
		last := s[2]
		if last == 8 || last == 4 {
			loc = &outputs[i]
		} else if last > 8 {
			struc = &outputs[i]
		}
	}
	return loc, struc
}

// looksTabular checks whether detected OCR spans exhibit multi-column row
// alignment (avoiding running SLANet_plus on pure single-column paragraphs).
func looksTabular(spans []ocrSpan) bool {
	if len(spans) < 4 {
		return false
	}
	// Group spans into approximate horizontal rows and count rows with >=2 spans.
	multiColRows := 0
	used := make([]bool, len(spans))
	for i := 0; i < len(spans); i++ {
		if used[i] {
			continue
		}
		cy := (spans[i].Y0 + spans[i].Y1) / 2
		hi := spans[i].Y1 - spans[i].Y0
		rowCount := 1
		used[i] = true
		for j := i + 1; j < len(spans); j++ {
			if used[j] {
				continue
			}
			cyj := (spans[j].Y0 + spans[j].Y1) / 2
			hj := spans[j].Y1 - spans[j].Y0
			tol := max(6.0, min(hi, hj)*0.75)
			if absFloat(cy-cyj) <= tol {
				used[j] = true
				rowCount++
			}
		}
		if rowCount >= 2 {
			multiColRows++
		}
	}
	return multiColRows >= 2
}

func detectExcelChromeOnStructured(st ocr.StructuredTable) bool {
	grid := st.Grid()
	if len(grid) < 2 || len(grid[0]) < 2 {
		return false
	}
	// Check if row 0 is A, B, C... or col 0 is 1, 2, 3...
	colSeq := 0
	for c, cell := range grid[0] {
		t := strings.TrimSpace(cell)
		if t == "" && c == 0 {
			continue
		}
		if len(t) == 1 && t[0] >= 'A' && t[0] <= 'Z' {
			colSeq++
		}
	}
	if colSeq >= 2 && colSeq >= len(grid[0])-1 {
		return true
	}
	return false
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// ConfigureDefault wires or unwires the global ocr.RegisterEngineHook using the
// lazy-loaded ONNX pipeline stored in dir. When enabled is false or models are
// not installed, the hook is cleared so OCR transparently uses the system engine.
func ConfigureDefault(dir string, enabled bool) {
	if !enabled || dir == "" || !CheckStatus(dir).Ready {
		ocr.RegisterEngineHook(nil)
		if !enabled {
			ResetDefault()
		}
		return
	}
	ocr.RegisterEngineHook(func(img image.Image, language string) (ocr.Result, bool, error) {
		pipe, err := getOrOpenDefault(dir)
		if err != nil {
			return ocr.Result{}, false, err
		}
		res, err := pipe.Analyze(img, language)
		if err != nil {
			return ocr.Result{}, false, err
		}
		return res, true, nil
	})
}

func getOrOpenDefault(dir string) (*Pipeline, error) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	if defaultPipe != nil && defaultPipe.dir == dir {
		return defaultPipe, nil
	}
	if defaultPipe != nil {
		defaultPipe.Close()
		defaultPipe = nil
	}
	pipe, err := Open(dir)
	if err != nil {
		return nil, err
	}
	defaultPipe = pipe
	return pipe, nil
}

// ResetDefault closes any cached ONNX Runtime sessions.
func ResetDefault() {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	if defaultPipe != nil {
		defaultPipe.Close()
		defaultPipe = nil
	}
}
