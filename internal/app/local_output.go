package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	"pinweld/internal/fileutil"
	"pinweld/internal/pdf"
)

const defaultFilename = "{kind}_{date}_{time}"

var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

func validFilename(name string) bool {
	if strings.TrimSpace(name) == "" || name == "." || name == ".." || len(name) > 160 ||
		strings.ContainsAny(name, `/\:*?"<>|`) || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	// Windows rejects filenames ending with a trailing space or period, as well
	// as DOS device names (CON, PRN, AUX, NUL, COM1-9, LPT1-9).
	if strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return false
	}
	rendered := outputName(name, "截图", time.Time{}, image.Pt(1, 1))
	if strings.ContainsAny(rendered, "{}") {
		return false
	}
	stem := rendered
	if dot := strings.IndexByte(stem, '.'); dot >= 0 {
		stem = stem[:dot]
	}
	if windowsReservedNames[strings.ToUpper(strings.TrimRight(stem, " "))] {
		return false
	}
	return true
}

func outputName(template, kind string, instant time.Time, size image.Point) string {
	return strings.NewReplacer("{kind}", kind, "{date}", instant.Format("2006-01-02"),
		"{time}", instant.Format("15-04-05"), "{width}", itoa(size.X), "{height}", itoa(size.Y)).Replace(template)
}

type localOutput struct {
	dir, format, template string
	auto                  bool
}

func (a *app) localOutput() localOutput {
	return localOutput{dir: a.saveDir(), format: a.prefs.OutputFormat, template: a.prefs.Filename, auto: a.prefs.AutoSave}
}

var outputFormats = []string{"PNG", "JPG", "TIFF", "BMP", "GIF", "PDF"}

func outputFormat(ext string) (string, bool) {
	switch format := strings.ToUpper(strings.TrimPrefix(ext, ".")); format {
	case "JPEG":
		return "JPG", true
	case "TIF":
		return "TIFF", true
	case "PNG", "JPG", "TIFF", "BMP", "GIF", "PDF":
		return format, true
	default:
		return "PNG", false
	}
}

func encodeOutput(img *image.RGBA, format string) ([]byte, string, error) {
	var data bytes.Buffer
	var err error
	switch format {
	case "JPG":
		err = jpeg.Encode(&data, opaqueWhite(img), &jpeg.Options{Quality: 92})
	case "TIFF":
		err = tiff.Encode(&data, img, &tiff.Options{Compression: tiff.Deflate})
	case "BMP":
		err = bmp.Encode(&data, opaqueWhite(img))
	case "GIF":
		err = gif.Encode(&data, opaqueWhite(img), nil)
	case "PDF":
		out, err := pdf.Encode(img)
		return out, "pdf", err
	default:
		data, err := encodePNG(img)
		return data, "png", err
	}
	return data.Bytes(), strings.ToLower(format), err
}

func opaqueWhite(img *image.RGBA) *image.RGBA {
	if img.Opaque() {
		return img
	}
	opaque := image.NewRGBA(img.Bounds())
	draw.Draw(opaque, opaque.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(opaque, opaque.Bounds(), img, img.Bounds().Min, draw.Over)
	return opaque
}

func (out localOutput) write(img *image.RGBA, kind string, instant time.Time, quick bool, parent *mygo.Window) (string, error) {
	path, _, err := out.writeWithPNG(img, nil, kind, instant, quick, parent)
	return path, err
}

// writeWithPNG writes img to disk, reusing preEncodedPNG when the target format
// is PNG, and returns the encoded PNG bytes when the output format was PNG so
// callers (such as screenshot history) can reuse them without re-encoding.
func (out localOutput) writeWithPNG(img *image.RGBA, preEncodedPNG []byte, kind string, instant time.Time, quick bool, parent *mygo.Window) (string, []byte, error) {
	format, _ := outputFormat(out.format)
	ext := strings.ToLower(format)
	if !validFilename(out.template) {
		out.template = defaultFilename
	}
	base := outputName(out.template, kind, instant, img.Bounds().Size())
	if quick {
		var data []byte
		var err error
		if format == "PNG" && len(preEncodedPNG) > 0 {
			data = preEncodedPNG
		} else {
			data, _, err = encodeOutput(img, format)
			if err != nil {
				return "", nil, err
			}
		}
		path, err := writeUnique(out.dir, base, ext, data)
		if format == "PNG" {
			return path, data, err
		}
		return path, nil, err
	}
	extensions := []string{ext, "jpeg", "tif"}
	for _, other := range outputFormats {
		if other != format {
			extensions = append(extensions, strings.ToLower(other))
		}
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: "保存" + kind,
		DefaultPath: filepath.Join(out.dir, base+"."+ext),
		Message:     "可在文件名中指定 .png、.jpg、.tiff、.bmp、.gif 或 .pdf。",
		Filters:     []mygo.FileFilter{{Name: "图片 / PDF", Extensions: extensions}}})
	if err != nil || path == "" {
		return "", nil, err
	}
	format, ok := outputFormat(filepath.Ext(path))
	if !ok {
		return "", nil, errors.New("不支持的导出扩展名")
	}
	var data []byte
	if format == "PNG" && len(preEncodedPNG) > 0 {
		data = preEncodedPNG
	} else {
		data, _, err = encodeOutput(img, format)
		if err != nil {
			return "", nil, err
		}
	}
	if err := fileutil.WriteFile(path, data, 0o644); err != nil {
		return "", nil, err
	}
	if format == "PNG" {
		return path, data, nil
	}
	return path, nil, nil
}

func writeUnique(dir, base, ext string, data []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for index := 1; index <= 10000; index++ {
		name := base
		if index > 1 {
			name += fmt.Sprintf("-%d", index)
		}
		path := filepath.Join(dir, name+"."+ext)
		// Create exclusively with O_CREATE|O_EXCL instead of os.Link so quick
		// exports work on FAT32/exFAT/SMB shares and Windows without hard-link
		// restrictions, while still avoiding overwriting concurrent exports.
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			return "", err
		}
		_, writeErr := file.Write(data)
		if writeErr == nil {
			writeErr = file.Sync()
		}
		closeErr := file.Close()
		if writeErr != nil {
			_ = os.Remove(path)
			return "", writeErr
		}
		if closeErr != nil {
			_ = os.Remove(path)
			return "", closeErr
		}
		return path, nil
	}
	return "", errors.New("同名截图过多，请修改文件名模板")
}
