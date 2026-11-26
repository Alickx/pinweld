//go:build e2e

package main

// The app takes input from mygo-automation and shows its elements, so that a
// test drives the capture as a user does. Builds without the tag leave it out.
import (
	"image"
	"image/png"
	"os"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
	"golang.org/x/image/draw"
	"snipaste/internal/screen"
)

// Test builds can freeze a synthetic desktop to exercise the real editor and
// output flows deterministically, without recording the user's other apps.
// Production builds neither read this variable nor include the automation API.
func capturePermitted() bool {
	return os.Getenv("SNIPASTE_QA_FIXTURE") != "" || screen.Authorized()
}

func captureScreens() ([]screen.Shot, error) {
	path := os.Getenv("SNIPASTE_QA_FIXTURE")
	if path == "" {
		return screen.CaptureAll()
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	var shots []screen.Shot
	for _, d := range mygo.Screen.Displays() {
		b := d.Bounds
		bounds := image.Rect(b.X, b.Y, b.X+b.Width, b.Y+b.Height)
		scale := d.ScaleFactor
		pixels := image.NewRGBA(image.Rect(0, 0, int(float64(b.Width)*scale), int(float64(b.Height)*scale)))
		draw.ApproxBiLinear.Scale(pixels, pixels.Bounds(), img, img.Bounds(), draw.Src, nil)
		shots = append(shots, screen.Shot{Display: screen.Display{ID: uint32(d.ID), Bounds: bounds, Scale: scale}, Image: pixels})
	}
	return shots, nil
}
