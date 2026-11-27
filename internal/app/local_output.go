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
	"snipaste/internal/fileutil"
	"snipaste/internal/pdf"
)

const defaultFilename = "{kind}_{date}_{time}"

func validFilename(name string) bool {
	if strings.TrimSpace(name) == "" || name == "." || name == ".." || len(name) > 160 ||
		strings.ContainsAny(name, "/\\:") || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	return !strings.ContainsAny(outputName(name, "截图", time.Time{}, image.Pt(1, 1)), "{}")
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
	format, _ := outputFormat(out.format)
	ext := strings.ToLower(format)
	if !validFilename(out.template) {
		out.template = defaultFilename
	}
	base := outputName(out.template, kind, instant, img.Bounds().Size())
	if quick {
		data, _, err := encodeOutput(img, format)
		if err != nil {
			return "", err
		}
		return writeUnique(out.dir, base, ext, data)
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
		return "", err
	}
	format, ok := outputFormat(filepath.Ext(path))
	if !ok {
		return "", errors.New("不支持的导出扩展名")
	}
	data, _, err := encodeOutput(img, format)
	if err != nil {
		return "", err
	}
	return path, fileutil.WriteFile(path, data, 0o644)
}

func writeUnique(dir, base, ext string, data []byte) (string, error) {
	file, err := os.CreateTemp(dir, ".snipaste-export-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	for index := 1; index <= 10000; index++ {
		name := base
		if index > 1 {
			name += fmt.Sprintf("-%d", index)
		}
		path := filepath.Join(dir, name+"."+ext)
		err := os.Link(file.Name(), path)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("同名截图过多，请修改文件名模板")
}
