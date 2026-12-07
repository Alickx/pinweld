//go:build e2e

package app

// The app takes input from mygo-automation and shows its elements, so that a
// test drives the capture as a user does. Builds without the tag leave it out.
import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
	"golang.org/x/image/draw"
	"pinweld/internal/screen"
)

// Test builds can freeze a synthetic desktop to exercise the real editor and
// output flows deterministically, without recording the user's other apps.
// Production builds neither read this variable nor include the automation API.
func captureScreens(options screen.Options) ([]screen.Shot, error) {
	path := os.Getenv("PINWELD_QA_FIXTURE")
	if path == "permission-denied" {
		return nil, screen.ErrDenied
	}
	if path == "" {
		return screen.CaptureAll(options)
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

func scrollFrameSource(display screen.Display, region box, windows []screen.Window) (scrollSource, scrollStep) {
	paths := filepath.SplitList(os.Getenv("PINWELD_QA_SCROLL_FRAMES"))
	if len(paths) == 0 {
		return liveScrollSource(display, region), liveScrollStep(region, windows)
	}
	index := 0
	return func(screen.Options) (*image.RGBA, error) {
			return readImageFile(paths[index], imagePixelLimit)
		}, func(_ bool, points int, _ uint32) error {
			if points < 0 {
				index = max(index-1, 0)
			} else {
				index = min(index+1, len(paths)-1)
			}
			return nil
		}
}

func contentSavePath(win *mygo.Window, dir, ext string) (string, error) {
	if target := os.Getenv("PINWELD_QA_EXPORT_DIR"); target != "" {
		return filepath.Join(target, "recognized."+ext), nil
	}
	return contentSaveDialog(win, dir, ext)
}

func configureUpdateController(c *updateController) {
	version := normalizeVersion(os.Getenv("PINWELD_QA_UPDATE_VERSION"))
	if version == "" {
		return
	}
	marker := strings.TrimSpace(os.Getenv("PINWELD_QA_UPDATE_MARKER"))
	c.backend.updaterEnabled = func() bool { return true }
	c.backend.checkMyGo = func(context.Context) (*updateRelease, error) {
		return &updateRelease{
			Version:    version,
			Notes:      "### 测试更新\n\n- 验证安装完成后自动关闭更新窗口并重启",
			ReleaseURL: releasePageURL(version),
			CanInstall: true,
			Install: func(ctx context.Context, progress func(downloaded, total int64)) error {
				if progress != nil {
					progress(50, 100)
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(60 * time.Millisecond):
				}
				if progress != nil {
					progress(100, 100)
				}
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(120 * time.Millisecond):
				}
				if marker != "" {
					if err := os.WriteFile(marker, []byte(version+"\n"), 0o600); err != nil {
						return err
					}
				}
				return nil
			},
		}, nil
	}
}
