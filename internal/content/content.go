package content

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"time"

	"snipaste/internal/contentnative"
	"snipaste/internal/ocr"
)

type Result struct {
	OCR             ocr.Result
	Document        contentnative.Document
	LayoutAvailable bool
}

func Analyze(ctx context.Context, img image.Image, language string) (Result, error) {
	if img == nil || img.Bounds().Empty() {
		return Result{}, errors.New("没有要识别的图片")
	}
	text, err := ocr.AnalyzeContext(ctx, img, language, true)
	result := Result{OCR: text}
	if err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	size := img.Bounds().Size()
	if max(size.X, size.Y) <= 3600 && text.Text != "" {
		if interpreter, err := contentnative.NewInterpreter(); err == nil {
			var data bytes.Buffer
			if png.Encode(&data, img) == nil {
				deadline, cancel := context.WithTimeout(ctx, 12*time.Second)
				defer cancel()
				if layout, err := interpreter.ReadDocument(deadline, data.Bytes(), language); err == nil && strings.TrimSpace(layout.Text) != "" {
					result.Document, result.LayoutAvailable = layout, true
				}
			}
		}
	}
	return result, ctx.Err()
}

func (r Result) Tables() []contentnative.Table {
	if len(r.Document.Tables) > 0 {
		return r.Document.Tables
	}
	if len(r.OCR.Table) == 0 {
		return nil
	}
	return []contentnative.Table{TableFromRows(r.OCR.Table)}
}

func (r Result) DocumentText() string {
	if strings.TrimSpace(r.Document.Text) != "" {
		return r.Document.Text
	}
	return r.OCR.Text
}

func Translate(ctx context.Context, text, source, target string) (string, error) {
	switch {
	case strings.TrimSpace(text) == "":
		return "", errors.New("请输入或识别要翻译的文字")
	case len([]rune(text)) > 10000:
		return "", errors.New("一次最多翻译 10,000 字符，请分段翻译")
	case source == target || source == "" || target == "":
		return "", errors.New("请选择不同的源语言和目标语言")
	}
	interpreter, err := contentnative.NewInterpreter()
	if err != nil {
		return "", errors.New("本机翻译需要 macOS 26 或更高版本及随 App 打包的翻译模块")
	}
	translated, err := interpreter.Translate(ctx, text, source, target)
	switch {
	case errors.Is(err, contentnative.ErrModelsMissing):
		return "", errors.New("尚未安装语言包。请在系统设置 → 通用 → 语言与地区 → 翻译语言下载源语言和目标语言")
	case errors.Is(err, contentnative.ErrLanguagePair):
		return "", errors.New("系统翻译不支持此语言组合")
	case errors.Is(err, errors.ErrUnsupported):
		return "", errors.New("本机翻译需要 macOS 26 或更高版本")
	case err != nil:
		return "", err
	default:
		return translated, nil
	}
}
