package screen

import (
	"errors"
	"fmt"
	"image"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

func TestSCKCompletionCanRunInline(t *testing.T) {
	value, err := awaitSCK("test callback", func(id objc.ID) objc.ID { return id }, func(objc.ID) {
		t.Error("released a result delivered to the caller")
	}, func(block objc.Block) {
		block.Invoke(objc.ID(42), objc.ID(0))
	})
	if err != nil || value != 42 {
		t.Fatalf("completion = %d, %v", value, err)
	}
}

func TestSCKLateCompletionReleasesResult(t *testing.T) {
	var copied objc.Block
	var released objc.ID
	value, err := awaitSCKFor(0, "test timeout", func(id objc.ID) objc.ID { return id }, func(id objc.ID) {
		released = id
	}, func(block objc.Block) { copied = block.Copy() })
	defer copied.Release()
	if err == nil || value != 0 {
		t.Fatalf("timeout = %d, %v", value, err)
	}
	copied.Invoke(objc.ID(42), objc.ID(0))
	if released != 42 {
		t.Fatalf("late result not released: %d", released)
	}
}

func TestSCKPermissionError(t *testing.T) {
	if err := loadSCK(); err != nil {
		t.Skip(err)
	}
	if err := load(); err != nil {
		t.Fatal(err)
	}
	preflight := cg.preflight
	t.Cleanup(func() { cg.preflight = preflight })
	defer sckPool()()
	if sckErrorDomain == 0 {
		t.Fatal("missing SCStreamErrorDomain")
	}
	otherDomain := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), "OtherDomain")
	for _, tc := range []struct {
		name      string
		domain    objc.ID
		code      int
		preflight bool
		denied    bool
	}{
		{"actual denial despite a positive preflight", objc.ID(sckErrorDomain), sckUserDeclined, true, true},
		{"other SCK failure with a negative preflight", objc.ID(sckErrorDomain), -3802, false, false},
		{"same code in another domain", otherDomain, sckUserDeclined, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cg.preflight = func() bool { return tc.preflight }
			failure := objc.ID(objc.GetClass("NSError")).Send(objc.RegisterName("errorWithDomain:code:userInfo:"), tc.domain, tc.code, objc.ID(0))
			got := sckError("test capture", failure)
			if errors.Is(got, ErrDenied) != tc.denied || !strings.Contains(got.Error(), fmt.Sprint(tc.code)) {
				t.Fatalf("SCK capture error = %v, want denied = %t with code %d", got, tc.denied, tc.code)
			}
		})
	}
}

func TestCapturePermissionPreflight(t *testing.T) {
	if err := load(); err != nil {
		t.Fatal(err)
	}
	preflight := cg.preflight
	t.Cleanup(func() { cg.preflight = preflight })
	checks := 0
	cg.preflight = func() bool {
		checks++
		return false
	}
	shots, err := captureDisplays([]Display{{ID: 1}, {ID: 2}}, Options{})
	if !errors.Is(err, ErrDenied) || shots != nil || checks != 1 {
		t.Fatalf("unauthorized batch: %d shots, %v, %d preflight checks", len(shots), err, checks)
	}
}

func TestCaptureBatchGeometryAndDenied(t *testing.T) {
	displays := []Display{
		{ID: 7, Bounds: image.Rect(0, 0, 100, 80), Scale: 1, Primary: true},
		{ID: 3, Bounds: image.Rect(-200, 0, 0, 90), Scale: 2},
	}
	shots, err := captureBatch(displays, func(display Display) (*image.RGBA, error) {
		scale := 1
		if display.Primary {
			scale = 2
		}
		return image.NewRGBA(image.Rect(0, 0, display.Bounds.Dx()*scale, display.Bounds.Dy()*scale)), nil
	})
	if err != nil || len(shots) != 2 {
		t.Fatalf("capture batch: %d shots, %v", len(shots), err)
	}
	for i, scale := range []float64{2, 1} {
		want := displays[i]
		want.Scale = scale
		if shots[i].Display != want {
			t.Errorf("shot %d: %+v, want %+v", i, shots[i].Display, want)
		}
	}
	_, err = captureBatch(displays, func(display Display) (*image.RGBA, error) {
		if display.Primary {
			return nil, ErrUnsupported
		}
		return nil, ErrDenied
	})
	if !errors.Is(err, ErrDenied) {
		t.Fatalf("batch with a denied display: %v", err)
	}
}

func TestLiveScreenCaptureKit(t *testing.T) {
	if os.Getenv("SNIPASTE_TEST_LIVE_CAPTURE") != "1" {
		t.Skip("requires an authorized macOS desktop")
	}
	if !Authorized() {
		t.Fatal("screen recording preflight denied; allow the terminal in System Settings and restart it")
	}
	displays, err := Displays()
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	for _, options := range []Options{{}, {IncludeCursor: true}, {}} {
		shots, err := captureSCK(displays, options)
		if err != nil {
			t.Fatal(err)
		}
		for i, shot := range shots {
			display := displays[i]
			if shot.Display.ID != display.ID || shot.Display.Bounds != display.Bounds || shot.Display.Scale <= 0 {
				t.Fatalf("shot %d: %+v for %+v", i, shot.Display, display)
			}
			bounds := shot.Image.Bounds()
			if bounds.Empty() || shot.Image.RGBAAt(bounds.Dx()/2, bounds.Dy()/2).A != 255 {
				t.Fatalf("display %d did not produce an opaque image", display.ID)
			}
			t.Logf("display %d: %s points → %s pixels (%.2fx)", display.ID, display.Bounds.Size(), bounds.Size(), shot.Display.Scale)
		}
	}
	if _, err := Capture(displays[0]); err != nil {
		t.Fatal(err)
	}
	t.Logf("completed four captures in %s", time.Since(started).Round(time.Millisecond))
}
