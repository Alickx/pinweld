package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo"
	"snipaste/internal/fileutil"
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

func encodeOutput(img *image.RGBA, format string) ([]byte, string, error) {
	if format != "JPG" {
		data, err := encodePNG(img)
		return data, "png", err
	}
	opaque := image.NewRGBA(img.Bounds())
	draw.Draw(opaque, opaque.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(opaque, opaque.Bounds(), img, img.Bounds().Min, draw.Over)
	var data bytes.Buffer
	err := jpeg.Encode(&data, opaque, &jpeg.Options{Quality: 92})
	return data.Bytes(), "jpg", err
}

func (out localOutput) write(img *image.RGBA, kind string, instant time.Time, quick bool, parent *mygo.Window) (string, error) {
	data, ext, err := encodeOutput(img, out.format)
	if err != nil {
		return "", err
	}
	if !validFilename(out.template) {
		out.template = defaultFilename
	}
	base := outputName(out.template, kind, instant, img.Bounds().Size())
	if quick {
		return writeUnique(out.dir, base, ext, data)
	}
	extensions := []string{ext}
	if ext == "jpg" {
		extensions = append(extensions, "jpeg")
	}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: parent, Title: "保存" + kind,
		DefaultPath: filepath.Join(out.dir, base+"."+ext),
		Filters:     []mygo.FileFilter{{Name: strings.ToUpper(ext) + " 图片", Extensions: extensions}}})
	if err != nil || path == "" {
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
