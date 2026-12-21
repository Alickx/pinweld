package onnxocr

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPostprocessDBDetectsTextBlobs(t *testing.T) {
	const mapW, mapH = 64, 32
	prob := make([]float32, mapW*mapH)
	// Paint two distinct probability blobs representing two adjacent table cells.
	for y := 6; y < 12; y++ {
		for x := 4; x < 20; x++ {
			prob[y*mapW+x] = 0.85
		}
		for x := 34; x < 54; x++ {
			prob[y*mapW+x] = 0.90
		}
	}
	boxes := postprocessDB(prob, mapW, mapH, 640, 320, 0.3, 0.5, 1.55)
	if len(boxes) != 2 {
		t.Fatalf("got %d boxes, want 2: %+v", len(boxes), boxes)
	}
	if boxes[0].X0 >= boxes[1].X0 {
		t.Fatalf("expected left-to-right ordering, got %+v", boxes)
	}
	if boxes[0].X1 > boxes[1].X0+5 {
		t.Fatalf("adjacent boxes should stay separated, got %+v", boxes)
	}
}

func TestDecodeCTC(t *testing.T) {
	// Dict: 0=blank, 1="1", 2="2", 3="A"
	dict := []string{"", "1", "2", "A"}
	// Sequence: blank, 1, 1, blank, 2, A, A -> "12A"
	seq := []int{0, 1, 1, 0, 2, 3, 3}
	steps := len(seq)
	classes := len(dict)
	data := make([]float32, steps*classes)
	for s, idx := range seq {
		data[s*classes+idx] = 0.95
	}
	text, conf := decodeCTC(data, steps, classes, dict)
	if text != "12A" {
		t.Fatalf("got %q, want %q", text, "12A")
	}
	if conf < 0.9 {
		t.Fatalf("unexpected confidence %f", conf)
	}
}

func TestBuildSLANetDict(t *testing.T) {
	meta := "<thead>\n</thead>\n<tbody>\n</tbody>\n<tr>\n</tr>\n<td>\n</td>\n<td\n>\n colspan=\"2\"\n rowspan=\"2\"\n"
	dict := buildSLANetDict(meta)
	if dict[0] != "sos" || dict[len(dict)-1] != "eos" {
		t.Fatalf("expected sos..eos framing, got %v", dict)
	}
	hasMergedTD := false
	for _, tok := range dict {
		if tok == "<td>" {
			t.Fatalf("bare <td> should be removed when merge_no_span_structure=true: %v", dict)
		}
		if tok == "<td></td>" {
			hasMergedTD = true
		}
	}
	if !hasMergedTD {
		t.Fatalf("expected <td></td> in dict: %v", dict)
	}
}

func TestAssembleSLANetTableWithColspanAndRowspan(t *testing.T) {
	// Table layout:
	// Row 0: [Merged Title (colspan=2)] | [备注 (rowspan=2)]
	// Row 1: [产品]                     | [数量]
	// Row 2: [Pro]                      | [12]       | [正常]
	tokens := []string{
		"<tr>",
		"<td", ` colspan="2"`, ">", "</td>",
		"<td", ` rowspan="2"`, ">", "</td>",
		"</tr>",
		"<tr>",
		"<td></td>", "<td></td>",
		"</tr>",
		"<tr>",
		"<td></td>", "<td></td>", "<td></td>",
		"</tr>",
	}
	cellBoxes := []slaCellBox{
		{X0: 0, Y0: 0, X1: 200, Y1: 40},   // (0,0) colspan=2
		{X0: 200, Y0: 0, X1: 300, Y1: 80}, // (0,2) rowspan=2
		{X0: 0, Y0: 40, X1: 100, Y1: 80},  // (1,0)
		{X0: 100, Y0: 40, X1: 200, Y1: 80},
		{X0: 0, Y0: 80, X1: 100, Y1: 120},
		{X0: 100, Y0: 80, X1: 200, Y1: 120},
		{X0: 200, Y0: 80, X1: 300, Y1: 120},
	}
	spans := []ocrSpan{
		{Text: "销售汇总", X0: 60, Y0: 10, X1: 140, Y1: 30},
		{Text: "备注", X0: 220, Y0: 28, X1: 270, Y1: 52},
		{Text: "产品", X0: 20, Y0: 50, X1: 80, Y1: 70},
		{Text: "数量", X0: 120, Y0: 50, X1: 180, Y1: 70},
		{Text: "Pro", X0: 20, Y0: 90, X1: 70, Y1: 110},
		{Text: "12", X0: 130, Y0: 90, X1: 170, Y1: 110},
		{Text: "正常", X0: 220, Y0: 90, X1: 280, Y1: 110},
	}

	st, ok := assembleSLANetTable(tokens, cellBoxes, spans)
	if !ok {
		t.Fatal("assembleSLANetTable failed")
	}
	if st.Rows != 3 || st.Columns != 3 {
		t.Fatalf("got %dx%d, want 3x3", st.Rows, st.Columns)
	}
	if len(st.Cells) != 7 {
		t.Fatalf("got %d cells, want 7", len(st.Cells))
	}
	if st.Cells[0].ColumnSpan != 2 || st.Cells[0].Text != "销售汇总" {
		t.Fatalf("cell 0 = %+v", st.Cells[0])
	}
	if st.Cells[1].Row != 0 || st.Cells[1].Column != 2 || st.Cells[1].RowSpan != 2 || st.Cells[1].Text != "备注" {
		t.Fatalf("cell 1 = %+v", st.Cells[1])
	}
	grid := st.Grid()
	if grid[1][0] != "产品" || grid[1][1] != "数量" || grid[2][0] != "Pro" || grid[2][1] != "12" || grid[2][2] != "正常" {
		t.Fatalf("unexpected grid: %#v", grid)
	}
}

func TestPreprocessShapes(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)

	detData, detShape, _, _ := preprocessDet(img, 960)
	if len(detShape) != 4 || detShape[1] != 3 || detShape[2]%32 != 0 || detShape[3]%32 != 0 {
		t.Fatalf("bad det shape: %v", detShape)
	}
	if int64(len(detData)) != 3*detShape[2]*detShape[3] {
		t.Fatalf("det data len mismatch: %d vs %v", len(detData), detShape)
	}

	slaData, slaShape, maxSide := preprocessSLANet(img)
	if maxSide != 320 || len(slaShape) != 4 || slaShape[2] != 488 || slaShape[3] != 488 {
		t.Fatalf("bad slanet shape: %v maxSide=%v", slaShape, maxSide)
	}
	if len(slaData) != 3*488*488 {
		t.Fatalf("bad slanet len: %d", len(slaData))
	}
}

func TestCheckStatusMissingDir(t *testing.T) {
	st := CheckStatus(t.TempDir())
	if st.Ready {
		t.Fatal("empty dir should not be Ready")
	}
	if len(st.MissingAssets) != 4 {
		t.Fatalf("expected 4 missing assets, got %v", st.MissingAssets)
	}
	if len(Assets("https://hf-mirror.com")) < 4 {
		t.Fatal("expected at least 4 assets on supported desktop platforms")
	}
}

func TestPreprocessRecBatchMatchesSingle(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 400; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8((x * 3) % 256), G: uint8((y * 5) % 256), B: uint8((x + y) % 256), A: 255})
		}
	}
	boxes := []detBox{
		{X0: 10, Y0: 10, X1: 90, Y1: 42},
		{X0: 10, Y0: 50, X1: 170, Y1: 82},
	}
	_, _, _, _, w0 := recTargetWidth(img, boxes[0])
	_, _, _, _, w1 := recTargetWidth(img, boxes[1])
	maxW := max(w0, w1)
	batchData, batchShape := preprocessRecBatch(img, boxes, maxW)
	if len(batchShape) != 4 || batchShape[0] != 2 || batchShape[1] != 3 || batchShape[2] != 48 || batchShape[3] != int64(maxW) {
		t.Fatalf("unexpected batch shape: %v", batchShape)
	}
	single0, _ := preprocessRec(img, boxes[0])
	planeBatch := 48 * maxW
	planeSingle := 48 * w0
	for c := 0; c < 3; c++ {
		for y := 0; y < 48; y++ {
			for x := 0; x < w0; x++ {
				got := batchData[c*planeBatch+y*maxW+x]
				want := single0[c*planeSingle+y*w0+x]
				if got != want {
					t.Fatalf("batch[0] mismatch at c=%d y=%d x=%d: got %v want %v", c, y, x, got, want)
				}
			}
			for x := w0; x < maxW; x++ {
				if got := batchData[c*planeBatch+y*maxW+x]; got != 0 {
					t.Fatalf("expected 0 padding at c=%d y=%d x=%d, got %v", c, y, x, got)
				}
			}
		}
	}
}

func TestCheckStatusCoreReadyWithoutTable(t *testing.T) {
	if !PlatformSupported() {
		t.Skip("unsupported platform")
	}
	dir := t.TempDir()
	dummy := make([]byte, 2048)
	for _, name := range []string{RuntimeLibName(), detModelFile, recModelFile} {
		if err := os.WriteFile(filepath.Join(dir, name), dummy, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	st := CheckStatus(dir)
	if !st.CoreReady {
		t.Fatalf("expected CoreReady=true when runtime+det+rec exist: %+v", st)
	}
	if st.Ready {
		t.Fatalf("expected Ready=false while table model is missing: %+v", st)
	}
}

func TestDefaultPipeIdleUnload(t *testing.T) {
	prev := idleTimeout
	idleTimeout = 30 * time.Millisecond
	defer func() {
		idleTimeout = prev
		ResetDefault()
	}()

	p := &Pipeline{dir: "fake"}
	defaultMu.Lock()
	defaultPipe = p
	defaultMu.Unlock()

	touchDefaultIdle(p)
	time.Sleep(120 * time.Millisecond)

	defaultMu.Lock()
	stillLoaded := defaultPipe != nil
	defaultMu.Unlock()
	if stillLoaded {
		t.Fatal("expected defaultPipe to auto-unload after idleTimeout")
	}
}

// TestAssetsPreferDomesticMirrors pins the production download order: ModelScope
// for the OCR models, hf-mirror.com for the table model, and Aliyun PyPI for the
// ONNX Runtime wheel, so mainland users avoid huggingface.co and pythonhosted.org.
func TestAssetsPreferDomesticMirrors(t *testing.T) {
	const (
		detModelScope = "https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.9.2/onnx/PP-OCRv4/det/ch_PP-OCRv4_det_mobile.onnx"
		recModelScope = "https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.9.2/onnx/PP-OCRv4/rec/ch_PP-OCRv4_rec_mobile.onnx"
		detSHA256     = "d2a7720d45a54257208b1e13e36a8479894cb74155a5efe29462512d42f49da9"
		recSHA256     = "48fc40f24f6d2a207a2b1091d3437eb3cc3eb6b676dc3ef9c37384005483683b"
	)
	byFilename := func(list []Asset) map[string]Asset {
		m := make(map[string]Asset, len(list))
		for _, a := range list {
			m[a.Filename] = a
		}
		return m
	}

	def := byFilename(Assets(""))
	if got := def[detModelFile]; got.URLs[0] != detModelScope || got.SHA256 != detSHA256 {
		t.Fatalf("det model = %q / %s, want %q / %s", got.URLs[0], got.SHA256, detModelScope, detSHA256)
	}
	if got := def[recModelFile]; got.URLs[0] != recModelScope || got.SHA256 != recSHA256 {
		t.Fatalf("rec model = %q / %s, want %q / %s", got.URLs[0], got.SHA256, recModelScope, recSHA256)
	}
	const tableMirror = "https://hf-mirror.com/opticsWolf/slanet-plus-onnx/resolve/main/slanet-plus.onnx"
	if got := def[tableModelFile]; got.URLs[0] != tableMirror {
		t.Fatalf("table model = %q, want %q", got.URLs[0], tableMirror)
	}

	custom := byFilename(Assets("https://mirror.example"))
	for _, name := range []string{detModelFile, recModelFile, tableModelFile} {
		if got := custom[name].URLs[0]; !strings.HasPrefix(got, "https://mirror.example/") {
			t.Fatalf("%s = %q, want user mirror first", name, got)
		}
	}

	if PlatformSupported() {
		const aliyun = "https://mirrors.aliyun.com/pypi/"
		if got := ortArchiveAsset().URLs[0]; !strings.HasPrefix(got, aliyun) {
			t.Fatalf("runtime wheel = %q, want %s prefix", got, aliyun)
		}
	}
}

// TestLiveInstallAndInference verifies real network download, wheel extraction,
// purego ONNX Runtime loading, model metadata reading, and inference when
// PINWELD_LIVE_ONNX_TEST=1 is set.
func TestLiveInstallAndInference(t *testing.T) {
	if os.Getenv("PINWELD_LIVE_ONNX_TEST") == "" {
		t.Skip("set PINWELD_LIVE_ONNX_TEST=1 to run live download & ONNX inference test")
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := Install(ctx, dir, "", func(p Progress) {
		if p.Stage != "downloading" {
			t.Logf("[%d/%d] %s %s", p.Index+1, p.Total, p.Stage, p.AssetName)
		}
	}); err != nil {
		t.Fatalf("Install failed: %v", err)
	}
	st := CheckStatus(dir)
	if !st.Ready {
		t.Fatalf("expected Ready after Install, got %+v", st)
	}
	t.Logf("Installed %.1f MB in %s", float64(st.InstalledBytes)/(1024*1024), dir)

	pipe, err := Open(dir)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer pipe.Close()

	img := image.NewRGBA(image.Rect(0, 0, 256, 128))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	res, err := pipe.Analyze(img, "")
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	t.Logf("Analyze succeeded: engine=%s regions=%d", res.Engine, len(res.Regions))
}
