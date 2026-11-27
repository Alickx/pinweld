package pdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"math"
)

// Encode encodes a single RGBA image onto a fitted A4 PDF page.
func Encode(img *image.RGBA) ([]byte, error) {
	if img == nil || img.Bounds().Empty() {
		return nil, errors.New("没有可导出的图片")
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	var pixels bytes.Buffer
	compressed := zlib.NewWriter(&pixels)
	row := make([]byte, width*3)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		start := img.PixOffset(bounds.Min.X, y)
		for x := 0; x < width; x++ {
			pixel := img.Pix[start+x*4:][:4]
			white := 255 - pixel[3]
			for channel := range 3 {
				row[x*3+channel] = byte(min(int(pixel[channel])+int(white), 255))
			}
		}
		if _, err := compressed.Write(row); err != nil {
			return nil, err
		}
	}
	if err := compressed.Close(); err != nil {
		return nil, err
	}
	pageW, pageH := 595.28, 841.89
	if width > height {
		pageW, pageH = pageH, pageW
	}
	scale := math.Min((pageW-48)/float64(width), (pageH-48)/float64(height))
	drawW, drawH := float64(width)*scale, float64(height)*scale
	content := fmt.Sprintf("q\n%.6f 0 0 %.6f %.6f %.6f cm\n/Im0 Do\nQ\n", drawW, drawH, (pageW-drawW)/2, (pageH-drawH)/2)
	var pdf bytes.Buffer
	var offsets []int
	pdf.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	object := func(body string, stream []byte) {
		offsets = append(offsets, pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\n", len(offsets), body)
		if stream != nil {
			pdf.WriteString("stream\n")
			pdf.Write(stream)
			pdf.WriteString("\nendstream\n")
		}
		pdf.WriteString("endobj\n")
	}
	object("<< /Type /Catalog /Pages 2 0 R >>", nil)
	object("<< /Type /Pages /Kids [3 0 R] /Count 1 >>", nil)
	object(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>", pageW, pageH), nil)
	object(fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>", width, height, pixels.Len()), pixels.Bytes())
	object(fmt.Sprintf("<< /Length %d >>", len(content)), []byte(content))
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return pdf.Bytes(), nil
}
