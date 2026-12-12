//go:build windows

package ocr

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// SystemSupported reports whether this platform provides a built-in OCR engine.
func SystemSupported() bool { return true }

// BarcodeSupported reports whether barcode / QR detection is available.
func BarcodeSupported() bool { return false }

// FaceSupported reports whether face detection is available for privacy redaction.
func FaceSupported() bool { return false }

// ObjectSupported reports whether object saliency detection is available for smart erase.
func ObjectSupported() bool { return false }

// errUnavailable is returned when Windows OCR is unavailable on the host.
var errUnavailable = ErrUnavailable

// winOCRScript invokes the built-in Windows.Media.Ocr.OcrEngine WinRT API via
// PowerShell without external binaries or cgo. It reads the PNG path and
// optional BCP-47 language tag from environment variables and prints a JSON
// array of word/line bounding boxes normalized to [0, 1].
//
// Each line emits both line-level and word-level regions; for dense tables
// (Excel, Feishu Bitable, web admin tables) emitting word-clusters separated by
// wide horizontal gaps prevents adjacent cells on the same row from being fused
// into a single text line before grid/column reconstruction runs.
const winOCRScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.Storage.StorageFile, Windows.Storage, ContentType=WindowsRuntime]
$null = [Windows.Storage.Streams.IRandomAccessStream, Windows.Storage.Streams, ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapDecoder, Windows.Graphics.Imaging, ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.SoftwareBitmap, Windows.Graphics.Imaging, ContentType=WindowsRuntime]
$null = [Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType=WindowsRuntime]
$null = [Windows.Media.Ocr.OcrResult, Windows.Foundation, ContentType=WindowsRuntime]
$null = [Windows.Globalization.Language, Windows.Globalization, ContentType=WindowsRuntime]

$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
    $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation` + "`" + `1'
})[0]

function Await($WinRtTask, $ResultType) {
    $netTask = $asTaskGeneric.MakeGenericMethod($ResultType).Invoke($null, @($WinRtTask))
    $netTask.Wait(-1) | Out-Null
    return $netTask.Result
}

$imgPath = $env:PINWELD_OCR_IMAGE
$langTag = $env:PINWELD_OCR_LANG
$includeWords = $env:PINWELD_OCR_WORDS -eq '1'

$engine = $null
if ($langTag -and $langTag.Trim().Length -gt 0) {
    try {
        $lang = [Windows.Globalization.Language]::new($langTag.Trim())
        if ([Windows.Media.Ocr.OcrEngine]::IsLanguageSupported($lang)) {
            $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage($lang)
        }
    } catch {}
}
if ($null -eq $engine) {
    $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
}
if ($null -eq $engine) {
    $avail = [Windows.Media.Ocr.OcrEngine]::AvailableRecognizerLanguages
    if ($avail.Count -gt 0) {
        $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage($avail[0])
    }
}
if ($null -eq $engine) {
    Write-Error "Windows OCR engine is unavailable; install an OCR language pack in Windows Settings."
    exit 2
}

$file = Await ([Windows.Storage.StorageFile]::GetFileFromPathAsync($imgPath)) ([Windows.Storage.StorageFile])
$stream = Await ($file.OpenAsync([Windows.Storage.FileAccessMode]::Read)) ([Windows.Storage.Streams.IRandomAccessStream])
try {
    $decoder = Await ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
    $bitmap = Await ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
    $w = [double]$bitmap.PixelWidth
    $h = [double]$bitmap.PixelHeight
    if ($w -le 0 -or $h -le 0) {
        Write-Output "[]"
        exit 0
    }
    $ocrResult = Await ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])
    $items = New-Object System.Collections.Generic.List[object]
    foreach ($line in $ocrResult.Lines) {
        $words = $line.Words
        if ($null -eq $words -or $words.Count -eq 0) { continue }
        # Split a WinRT OcrLine into sub-segments when horizontal gap between
        # consecutive words exceeds 1.1x the word height (typical table cell gap).
        $segText = ""
        $segWords = @()
        $minX = [double]::PositiveInfinity
        $minY = [double]::PositiveInfinity
        $maxX = 0.0
        $maxY = 0.0
        $prevRight = -1.0
        $prevH = 0.0
        foreach ($word in $words) {
            $r = $word.BoundingRect
            if ($prevRight -ge 0 -and ($r.X - $prevRight) -gt ([Math]::Max($prevH, $r.Height) * 1.1)) {
                if ($segText.Trim().Length -gt 0) {
                    $items.Add([PSCustomObject]@{
                        t = $segText
                        x = $minX / $w
                        y = $minY / $h
                        w = ($maxX - $minX) / $w
                        h = ($maxY - $minY) / $h
                        words = $segWords
                    })
                }
                $segText = ""
                $segWords = @()
                $minX = [double]::PositiveInfinity
                $minY = [double]::PositiveInfinity
                $maxX = 0.0
                $maxY = 0.0
            }
            if ($segText.Length -gt 0) {
                # Join CJK characters without inserting extra spaces.
                $lastCh = $segText[$segText.Length - 1]
                $nextCh = $word.Text[0]
                if ([int]$lastCh -le 0x2E7F -or [int]$nextCh -le 0x2E7F) {
                    $segText += " "
                }
            }
            if ($includeWords) {
                $segWords += [PSCustomObject]@{
                    start = $segText.Length
                    end = $segText.Length + $word.Text.Length
                    x = $r.X / $w
                    y = $r.Y / $h
                    w = $r.Width / $w
                    h = $r.Height / $h
                }
            }
            $segText += $word.Text
            if ($r.X -lt $minX) { $minX = $r.X }
            if ($r.Y -lt $minY) { $minY = $r.Y }
            if (($r.X + $r.Width) -gt $maxX) { $maxX = $r.X + $r.Width }
            if (($r.Y + $r.Height) -gt $maxY) { $maxY = $r.Y + $r.Height }
            $prevRight = $r.X + $r.Width
            $prevH = $r.Height
        }
        if ($segText.Trim().Length -gt 0) {
            $items.Add([PSCustomObject]@{
                t = $segText
                x = $minX / $w
                y = $minY / $h
                w = ($maxX - $minX) / $w
                h = ($maxY - $minY) / $h
                words = $segWords
            })
        }
    }
    if ($items.Count -eq 0) {
        Write-Output "[]"
    } else {
        ConvertTo-Json -InputObject $items -Compress -Depth 3
    }
} finally {
    $stream.Dispose()
}
`

type winOCRRegion struct {
	Text   string       `json:"t"`
	X      float32      `json:"x"`
	Y      float32      `json:"y"`
	Width  float32      `json:"w"`
	Height float32      `json:"h"`
	Words  []winOCRWord `json:"words"`
}

type winOCRWord struct {
	Start, End int     // UTF-16 offsets in the corresponding line.
	X          float32 `json:"x"`
	Y          float32 `json:"y"`
	Width      float32 `json:"w"`
	Height     float32 `json:"h"`
}

func recognizeImage(img image.Image, language string, options recognitionRequest) (Result, error) {
	if !options.text {
		return Result{}, nil
	}
	raw, err := encodePNG(img)
	if err != nil {
		return Result{}, err
	}
	return recognizePNG(raw, language, options)
}

// recognizePNG runs Windows.Media.Ocr on Windows 10/11 via built-in PowerShell
// (hidden window, UTF-16LE encoded command, no external dependencies).
//
// Note: Windows.Media.Ocr provides text OCR (and table reconstruction via our
// cross-platform visual grid engine). Native barcode/face/saliency detection is
// currently macOS Vision only and returns empty slices without failing text OCR.
func recognizePNG(data []byte, language string, options recognitionRequest) (Result, error) {
	if !options.text {
		return Result{}, nil
	}
	if len(data) == 0 {
		return Result{}, nil
	}
	// Validate PNG dimensions quickly before spawning PowerShell.
	if _, _, err := image.DecodeConfig(bytes.NewReader(data)); err != nil {
		return Result{}, fmt.Errorf("ocr: invalid image: %w", err)
	}

	tmpFile, err := os.CreateTemp("", "pinweld-ocr-*.png")
	if err != nil {
		return Result{}, fmt.Errorf("ocr: create temp image: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return Result{}, fmt.Errorf("ocr: write temp image: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return Result{}, fmt.Errorf("ocr: close temp image: %w", err)
	}

	absPath, err := filepath.Abs(tmpPath)
	if err != nil {
		absPath = tmpPath
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	shell := "powershell.exe"
	if _, err := exec.LookPath(shell); err != nil {
		return Result{}, ErrUnavailable
	}

	cmd := exec.CommandContext(ctx, shell,
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-EncodedCommand", encodeUTF16LEBase64(winOCRScript),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	words := "0"
	if options.textRanges != nil {
		words = "1"
	}
	cmd.Env = append(os.Environ(),
		"PINWELD_OCR_IMAGE="+absPath,
		"PINWELD_OCR_LANG="+mapWindowsOCRLanguage(language),
		"PINWELD_OCR_WORDS="+words,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		if ctx.Err() != nil {
			return Result{}, errors.New("ocr: Windows OCR timed out")
		}
		return Result{}, fmt.Errorf("ocr: Windows OCR failed: %s", msg)
	}

	raw := strings.TrimSpace(strings.TrimPrefix(stdout.String(), "\xef\xbb\xbf"))
	if raw == "" || raw == "[]" || raw == "null" {
		return Result{}, nil
	}
	// PowerShell ConvertTo-Json emits a single object rather than an array when
	// there is only 1 item unless wrapped, so accept both forms.
	var items []winOCRRegion
	if strings.HasPrefix(raw, "{") {
		var one winOCRRegion
		if err := json.Unmarshal([]byte(raw), &one); err != nil {
			return Result{}, fmt.Errorf("ocr: parse Windows OCR output: %w", err)
		}
		items = []winOCRRegion{one}
	} else if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return Result{}, fmt.Errorf("ocr: parse Windows OCR output: %w", err)
	}

	result := Result{Regions: make([]Region, 0, len(items))}
	lines := make([]line, 0, len(items))
	for _, it := range items {
		if options.textRanges != nil {
			for _, match := range options.textRanges(it.Text) {
				if match.valid(it.Text) {
					result.Regions = append(result.Regions, windowsTextRegion(it, match))
				}
			}
			continue
		}
		text := strings.TrimSpace(it.Text)
		if text == "" {
			continue
		}
		result.Regions = append(result.Regions, Region{
			Text:   text,
			X:      it.X,
			Y:      it.Y,
			Width:  it.Width,
			Height: it.Height,
		})
		lines = append(lines, line{
			text: text,
			x:    float64(it.X),
			y:    1 - float64(it.Y+it.Height),
			w:    float64(it.Width),
			h:    float64(it.Height),
		})
	}
	result.Text, result.Table = arrangeLines(lines)
	return result, nil
}

func windowsTextRegion(line winOCRRegion, match TextRange) Region {
	start, end := utf16Length(line.Text[:match.Start]), utf16Length(line.Text[:match.End])
	text := line.Text[match.Start:match.End]
	var matched Region
	for _, word := range line.Words {
		lo, hi := max(start, word.Start), min(end, word.End)
		if lo >= hi || word.Width <= 0 || word.Height <= 0 {
			continue
		}
		step := word.Width / float32(word.End-word.Start)
		x0 := word.X + float32(lo-word.Start)*step
		x1 := word.X + float32(hi-word.Start)*step
		if matched.Width == 0 {
			matched = Region{Text: text, X: x0, Y: word.Y, Width: x1 - x0, Height: word.Height}
			continue
		}
		left, top := min(matched.X, x0), min(matched.Y, word.Y)
		matched.Width = max(matched.X+matched.Width, x1) - left
		matched.Height = max(matched.Y+matched.Height, word.Y+word.Height) - top
		matched.X, matched.Y = left, top
	}
	if matched.Width > 0 {
		return matched
	}
	return estimatedTextRegion(Region{Text: line.Text, X: line.X, Y: line.Y, Width: line.Width, Height: line.Height}, match)
}

// mapWindowsOCRLanguage normalizes app BCP-47 tags (e.g. zh-Hans, zh-Hant) to
// the tags Windows.Media.Ocr language packs recognize.
func mapWindowsOCRLanguage(tag string) string {
	switch strings.TrimSpace(tag) {
	case "zh-Hans":
		return "zh-Hans-CN"
	case "zh-Hant":
		return "zh-Hant-TW"
	default:
		return strings.TrimSpace(tag)
	}
}

func encodeUTF16LEBase64(s string) string {
	buf := make([]byte, 0, len(s)*2)
	for _, r := range s {
		if r <= 0xFFFF {
			buf = append(buf, byte(r), byte(r>>8))
		} else {
			r -= 0x10000
			hi := 0xD800 + (r >> 10)
			lo := 0xDC00 + (r & 0x3FF)
			buf = append(buf, byte(hi), byte(hi>>8), byte(lo), byte(lo>>8))
		}
	}
	return base64.StdEncoding.EncodeToString(buf)
}
