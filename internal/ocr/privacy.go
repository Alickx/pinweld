package ocr

import (
	"image"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"
)

// TextRange identifies a substring by its half-open UTF-8 byte offsets.
type TextRange struct{ Start, End int }

func (r TextRange) valid(text string) bool {
	return r.Start >= 0 && r.End > r.Start && r.End <= len(text) &&
		utf8.RuneStart(text[r.Start]) && (r.End == len(text) || utf8.RuneStart(text[r.End]))
}

// AnalyzePrivacy locates only the requested text ranges and visual detections.
// It uses the original pixels to preserve the locations of small text and code regions.
func AnalyzePrivacy(img image.Image, language string, ranges func(string) []TextRange, codes, faces bool) (Result, error) {
	if img == nil || img.Bounds().Empty() || (ranges == nil && !codes && !faces) {
		return Result{}, nil
	}
	var result Result
	err := ErrUnavailable
	if SystemSupported() {
		raw, encodeErr := encodePNG(img)
		if encodeErr != nil {
			return Result{}, encodeErr
		}
		result, err = recognizePNG(raw, language, recognitionRequest{text: ranges != nil, codes: codes, faces: faces, textRanges: ranges})
	}
	if ranges != nil {
		if hook := currentEngineHook(); hook != nil {
			if offline, ok, hookErr := hook(img, language); ok && hookErr == nil {
				for _, region := range offline.Regions {
					for _, match := range ranges(region.Text) {
						if match.valid(region.Text) {
							candidate := estimatedTextRegion(region, match)
							if !slices.ContainsFunc(result.Regions, func(earlier Region) bool { return sameTextRegion(earlier, candidate) }) {
								result.Regions = append(result.Regions, candidate)
							}
						}
					}
				}
				if !codes && !faces {
					err = nil
				}
			}
		}
	}
	return result, err
}

func sameTextRegion(a, b Region) bool {
	w := min(a.X+a.Width, b.X+b.Width) - max(a.X, b.X)
	h := min(a.Y+a.Height, b.Y+b.Height) - max(a.Y, b.Y)
	if w <= 0 || h <= 0 || w*h < min(a.Width*a.Height, b.Width*b.Height)*0.5 {
		return false
	}
	normalize := func(text string) string { return strings.Join(strings.Fields(norm.NFKC.String(text)), "") }
	return strings.EqualFold(normalize(a.Text), normalize(b.Text))
}

// estimatedTextRegion uses glyph widths to subdivide boxes from engines that
// only provide a line or word box. Full-width characters and spaces matter
// when an address is surrounded by prose in another script.
func estimatedTextRegion(region Region, match TextRange) Region {
	advance := func(text string) float32 {
		var total float32
		for _, r := range text {
			switch {
			case unicode.IsMark(r):
			case unicode.IsSpace(r):
				total += 0.65
			case width.LookupRune(r).Kind() == width.EastAsianWide || width.LookupRune(r).Kind() == width.EastAsianFullwidth:
				total += 2
			default:
				total++
			}
		}
		return total
	}
	if total := advance(region.Text); total > 0 {
		scale := region.Width / total
		region.X += advance(region.Text[:match.Start]) * scale
		region.Width = advance(region.Text[match.Start:match.End]) * scale
	}
	region.Text = region.Text[match.Start:match.End]
	return region
}

func utf16Length(text string) int {
	length := 0
	for _, r := range text {
		length++
		if r > 0xffff {
			length++
		}
	}
	return length
}
