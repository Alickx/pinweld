// Package onnxocr implements an optional offline, CGO-free high-accuracy OCR
// and table recognition engine backed by ONNX Runtime + PP-OCRv4 (det/rec) +
// SLANet_plus (table structure).
//
// Models and the ONNX Runtime shared library are downloaded on demand into the
// application's data directory so the core app stays lightweight and runs
// identically on macOS and Windows.
package onnxocr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// ONNX Runtime release downloaded on demand (matches C API v17+ supported by internal/ort).
	ortVersion = "1.23.2"

	detModelFile   = "ch_PP-OCRv4_det_infer.onnx"
	recModelFile   = "ch_PP-OCRv4_rec_infer.onnx"
	tableModelFile = "slanet-plus.onnx"
)

// Asset describes one downloadable artifact required by the offline ONNX engine.
type Asset struct {
	Name       string   // display name
	Filename   string   // local filename under ModelDir
	URLs       []string // ordered mirror URLs (primary + fallback)
	SHA256     string   // optional hex SHA256 (verified if non-empty)
	ExtractLib string   // if non-empty, extract matching shared library from archive
}

// Status reports the installation state of the offline ONNX engine.
type Status struct {
	Dir               string
	RuntimeReady      bool
	DetReady          bool
	RecReady          bool
	TableReady        bool
	CoreReady         bool
	Ready             bool
	RuntimePath       string
	InstalledBytes    int64
	MissingAssets     []string
	PlatformSupported bool
}

// Progress reports download/extraction progress for UI feedback.
type Progress struct {
	AssetName  string
	Index      int
	Total      int
	Downloaded int64
	Size       int64
	Stage      string // "downloading", "extracting", "verifying", "done"
}

// RuntimeLibName returns the platform shared library filename stored in ModelDir.
func RuntimeLibName() string {
	switch runtime.GOOS {
	case "darwin":
		return "libonnxruntime.dylib"
	case "windows":
		return "onnxruntime.dll"
	default:
		return "libonnxruntime.so"
	}
}

// PlatformSupported reports whether an official ONNX Runtime CPU binary exists
// for the current OS/ARCH.
func PlatformSupported() bool {
	return ortArchiveAsset() != nil
}

func ortArchiveAsset() *Asset {
	// Official Microsoft ONNX Runtime wheels hosted on PyPI + Aliyun / Tsinghua
	// mirrors (all verified HTTP 200 and contain the exact native shared library
	// under onnxruntime/capi/). Wheels are standard ZIP archives.
	var pypiPath, libSuffix, ver string
	ver = ortVersion
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "darwin/arm64":
		pypiPath = "packages/1b/9e/f748cd64161213adeef83d0cb16cb8ace1e62fa501033acdd9f9341fff57/onnxruntime-1.23.2-cp312-cp312-macosx_13_0_arm64.whl"
		libSuffix = ".dylib"
	case "darwin/amd64":
		pypiPath = "packages/91/9d/a81aafd899b900101988ead7fb14974c8a58695338ab6a0f3d6b0100f30b/onnxruntime-1.23.2-cp312-cp312-macosx_13_0_x86_64.whl"
		libSuffix = ".dylib"
	case "windows/amd64":
		pypiPath = "packages/c0/b4/569d298f9fc4d286c11c45e85d9ffa9e877af12ace98af8cab52396e8f46/onnxruntime-1.23.2-cp312-cp312-win_amd64.whl"
		libSuffix = "onnxruntime.dll"
	case "windows/arm64":
		ver = "1.32.0"
		pypiPath = "packages/5d/e1/2ee4e15cebe7c2868e1d9ef391450db0951e6bbb2f01b2eb926722e19397/onnxruntime-1.32.0-cp312-cp312-win_arm64.whl"
		libSuffix = "onnxruntime.dll"
	case "linux/amd64":
		pypiPath = "packages/ef/88/9cc25d2bafe6bc0d4d3c1db3ade98196d5b355c0b273e6a5dc09c5d5d0d5/onnxruntime-1.23.2-cp312-cp312-manylinux_2_27_x86_64.manylinux_2_28_x86_64.whl"
		libSuffix = ".so"
	case "linux/arm64":
		pypiPath = "packages/3c/35/4e40f2fba272a6698d62be2cd21ddc3675edfc1a4b9ddefcc4648f115315/onnxruntime-1.23.2-cp312-cp312-manylinux_2_27_aarch64.manylinux_2_28_aarch64.whl"
		libSuffix = ".so"
	default:
		return nil
	}
	return &Asset{
		Name:     "识别运行库 " + ver,
		Filename: RuntimeLibName(),
		URLs: []string{
			"https://mirrors.aliyun.com/pypi/" + pypiPath,
			"https://pypi.tuna.tsinghua.edu.cn/" + pypiPath,
			"https://files.pythonhosted.org/" + pypiPath,
		},
		ExtractLib: libSuffix,
	}
}

// Models hosted on ModelScope (official RapidOCR v3.9.2 release). The det/rec
// files are byte-identical to the HuggingFace *_infer.onnx ones, so the local
// filenames stay the same.
const modelscopeBase = "https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.9.2/onnx/PP-OCRv4"

// Assets returns the complete manifest of files needed for the offline engine.
// Download order per asset is: a user-configured mirror prefix (when set), the
// ModelScope copy for det/rec, hf-mirror.com, then huggingface.co.
func Assets(mirrorBase string) []Asset {
	hf := "https://huggingface.co"
	hfMirror := "https://hf-mirror.com"
	mirrorBase = strings.TrimRight(strings.TrimSpace(mirrorBase), "/")

	// userMirror is the user-configured prefix, dropped when it is hf-mirror.com
	// itself so the URL list never carries the same host twice.
	userMirror := mirrorBase
	if userMirror == hfMirror {
		userMirror = ""
	}

	hfURLs := func(path string) []string {
		urls := make([]string, 0, 3)
		if userMirror != "" {
			urls = append(urls, userMirror+path)
		}
		return append(urls, hfMirror+path, hf+path)
	}
	// modelURLs keeps the ModelScope copy right after any user mirror.
	modelURLs := func(modelscopePath, hfPath string) []string {
		urls := make([]string, 0, 4)
		if userMirror != "" {
			urls = append(urls, userMirror+hfPath)
		}
		return append(urls, modelscopeBase+modelscopePath, hfMirror+hfPath, hf+hfPath)
	}

	var list []Asset
	if rt := ortArchiveAsset(); rt != nil {
		list = append(list, *rt)
	}
	list = append(list,
		Asset{
			Name:     "文字检测模型",
			Filename: detModelFile,
			URLs: modelURLs(
				"/det/ch_PP-OCRv4_det_mobile.onnx",
				"/SWHL/RapidOCR/resolve/main/PP-OCRv4/ch_PP-OCRv4_det_infer.onnx",
			),
			SHA256: "d2a7720d45a54257208b1e13e36a8479894cb74155a5efe29462512d42f49da9",
		},
		Asset{
			Name:     "文字识别模型",
			Filename: recModelFile,
			URLs: modelURLs(
				"/rec/ch_PP-OCRv4_rec_mobile.onnx",
				"/SWHL/RapidOCR/resolve/main/PP-OCRv4/ch_PP-OCRv4_rec_infer.onnx",
			),
			SHA256: "48fc40f24f6d2a207a2b1091d3437eb3cc3eb6b676dc3ef9c37384005483683b",
		},
		Asset{
			Name:     "表格结构模型",
			Filename: tableModelFile,
			URLs:     hfURLs("/opticsWolf/slanet-plus-onnx/resolve/main/slanet-plus.onnx"),
			SHA256:   "d57a942af6a2f57d6a4a0372573c696a2379bf5857c45e2ac69993f3b334514b",
		},
	)
	return list
}

// CheckStatus inspects dir for installed ONNX Runtime and OCR/Table models.
func CheckStatus(dir string) Status {
	st := Status{
		Dir:               dir,
		PlatformSupported: PlatformSupported(),
	}
	if dir == "" {
		return st
	}
	check := func(name string) (string, int64, bool) {
		p := filepath.Join(dir, name)
		info, err := os.Stat(p)
		if err != nil || info.IsDir() || info.Size() < 1024 {
			return p, 0, false
		}
		return p, info.Size(), true
	}
	var sz int64
	if p, s, ok := check(RuntimeLibName()); ok {
		st.RuntimeReady = true
		st.RuntimePath = p
		sz += s
	} else {
		st.MissingAssets = append(st.MissingAssets, RuntimeLibName())
	}
	if _, s, ok := check(detModelFile); ok {
		st.DetReady = true
		sz += s
	} else {
		st.MissingAssets = append(st.MissingAssets, detModelFile)
	}
	if _, s, ok := check(recModelFile); ok {
		st.RecReady = true
		sz += s
	} else {
		st.MissingAssets = append(st.MissingAssets, recModelFile)
	}
	if _, s, ok := check(tableModelFile); ok {
		st.TableReady = true
		sz += s
	} else {
		st.MissingAssets = append(st.MissingAssets, tableModelFile)
	}
	st.InstalledBytes = sz
	st.CoreReady = st.PlatformSupported && st.RuntimeReady && st.DetReady && st.RecReady
	st.Ready = st.CoreReady && st.TableReady
	return st
}

// Install downloads any missing ONNX Runtime / model files into dir.
// It writes atomically via temporary files and verifies SHA256 when provided.
func Install(ctx context.Context, dir, mirrorBase string, onProgress func(Progress)) error {
	if !PlatformSupported() {
		return fmt.Errorf("当前系统 %s/%s 暂不支持自动下载离线识别文件", runtime.GOOS, runtime.GOARCH)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	assets := Assets(mirrorBase)
	client := &http.Client{Timeout: 0} // bounded by ctx

	for idx, asset := range assets {
		if err := ctx.Err(); err != nil {
			return err
		}
		dst := filepath.Join(dir, asset.Filename)
		if info, err := os.Stat(dst); err == nil && !info.IsDir() && info.Size() > 1024 {
			continue
		}
		if err := downloadAsset(ctx, client, dir, asset, idx, len(assets), onProgress); err != nil {
			return fmt.Errorf("下载 %s 失败: %w", asset.Name, err)
		}
	}
	if onProgress != nil {
		onProgress(Progress{Index: len(assets), Total: len(assets), Stage: "done"})
	}
	return nil
}

// Remove deletes all downloaded ONNX models and runtime binaries from dir.
func Remove(dir string) error {
	if dir == "" {
		return nil
	}
	// Reset cached sessions before removing shared files (important on Windows
	// where open DLLs/files can otherwise block removal).
	ResetDefault()
	var errs []error
	for _, name := range []string{detModelFile, recModelFile, tableModelFile, RuntimeLibName()} {
		p := filepath.Join(dir, name)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func downloadAsset(ctx context.Context, client *http.Client, dir string, asset Asset, idx, total int, onProgress func(Progress)) error {
	var lastErr error
	for _, url := range asset.URLs {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := fetchOneURL(ctx, client, dir, url, asset, idx, total, onProgress)
		if err == nil {
			return nil
		}
		lastErr = err
	}
	if lastErr == nil {
		return errors.New("no download URL configured")
	}
	return lastErr
}

func fetchOneURL(ctx context.Context, client *http.Client, dir, url string, asset Asset, idx, total int, onProgress func(Progress)) error {
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Pinweld-Desktop/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d (%s)", resp.StatusCode, url)
	}

	tmp, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		tmp.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	writer := io.MultiWriter(tmp, hasher)
	buf := make([]byte, 64*1024)
	var downloaded int64
	lastReport := time.Time{}
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, wErr := writer.Write(buf[:n]); wErr != nil {
				return wErr
			}
			downloaded += int64(n)
			if onProgress != nil && time.Since(lastReport) >= 120*time.Millisecond {
				lastReport = time.Now()
				onProgress(Progress{
					AssetName:  asset.Name,
					Index:      idx,
					Total:      total,
					Downloaded: downloaded,
					Size:       resp.ContentLength,
					Stage:      "downloading",
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if asset.SHA256 != "" {
		if onProgress != nil {
			onProgress(Progress{AssetName: asset.Name, Index: idx, Total: total, Downloaded: downloaded, Size: resp.ContentLength, Stage: "verifying"})
		}
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, asset.SHA256) {
			return fmt.Errorf("SHA256 mismatch for %s: got %s, want %s", asset.Filename, got, asset.SHA256)
		}
	}

	dst := filepath.Join(dir, asset.Filename)
	if asset.ExtractLib != "" {
		if onProgress != nil {
			onProgress(Progress{AssetName: asset.Name, Index: idx, Total: total, Stage: "extracting"})
		}
		if err := extractSharedLib(tmpPath, dst, url, asset.ExtractLib); err != nil {
			return err
		}
		return nil
	}

	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func extractSharedLib(archivePath, dstPath, sourceURL, suffix string) error {
	lower := strings.ToLower(sourceURL)
	if strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".whl") {
		return extractFromZip(archivePath, dstPath, suffix)
	}
	return extractFromTgz(archivePath, dstPath, suffix)
}

func extractFromZip(archivePath, dstPath, suffix string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer zr.Close()

	suffixLower := strings.ToLower(suffix)
	var best *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		lower := strings.ToLower(base)
		// Skip helper provider libraries and Python pybind modules.
		if strings.Contains(lower, "providers") || strings.Contains(lower, "pybind") {
			continue
		}
		match := lower == suffixLower ||
			(strings.HasPrefix(lower, "libonnxruntime") && (strings.HasSuffix(lower, suffixLower) || strings.Contains(lower, suffixLower+"."))) ||
			(strings.HasPrefix(lower, "onnxruntime") && strings.HasSuffix(lower, suffixLower))
		if match {
			if best == nil || f.UncompressedSize64 > best.UncompressedSize64 {
				best = f
			}
		}
	}
	if best == nil {
		return fmt.Errorf("archive did not contain %s", suffix)
	}
	rc, err := best.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	return writeAtomicFile(dstPath, rc, 0o755)
}

func extractFromTgz(archivePath, dstPath, suffix string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	// Pick the largest regular shared library matching libonnxruntime*<suffix>
	// (the real binary, not a tiny symlink).
	var bestBytes []byte
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		lower := strings.ToLower(base)
		if !strings.HasPrefix(lower, "libonnxruntime") || !strings.Contains(lower, suffix) {
			continue
		}
		if strings.Contains(lower, "providers") {
			continue
		}
		if int64(len(bestBytes)) < hdr.Size {
			data, rErr := io.ReadAll(tr)
			if rErr != nil {
				return rErr
			}
			bestBytes = data
		}
	}
	if len(bestBytes) == 0 {
		return fmt.Errorf("archive did not contain libonnxruntime*%s", suffix)
	}
	tmp, err := os.CreateTemp(filepath.Dir(dstPath), ".lib-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(bestBytes); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, dstPath)
}

func writeAtomicFile(dst string, r io.Reader, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".extract-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, dst)
}
