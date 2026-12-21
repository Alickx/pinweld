package history

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

func picture() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 600; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 73, A: 255})
		}
	}
	return img
}

func TestHistoryRoundTripAndRestart(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	img := picture()
	e, err := s.Add(img, 2, "贴图", DefaultLimit)
	if err != nil {
		t.Fatal(err)
	}
	// A new Store reads exactly the same pixels and display scale after restart.
	s = New(dir)
	data, got, err := s.Read(e.ID)
	if err != nil || !got.CreatedAt.Equal(e.CreatedAt) {
		t.Fatalf("read = %+v, %v", got, err)
	}
	got.CreatedAt = e.CreatedAt
	if got != e {
		t.Fatalf("metadata = %+v, want %+v", got, e)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds() != img.Bounds() {
		t.Fatalf("size = %v", decoded.Bounds())
	}
	for _, p := range []image.Point{{0, 0}, {599, 399}, {321, 201}} {
		if decoded.At(p.X, p.Y) != img.At(p.X, p.Y) {
			t.Errorf("pixel at %v changed", p)
		}
	}
	entries, thumbs, err := s.Snapshot()
	if err != nil || len(entries) != 1 || len(thumbs) != 1 {
		t.Fatalf("snapshot: %d entries, %d thumbs, %v", len(entries), len(thumbs), err)
	}
	if b := thumbs[e.ID].Bounds(); b.Dx() != 225 || b.Dy() != 150 {
		t.Errorf("thumbnail = %v, want 225 x 150", b)
	}
	for _, path := range []string{s.path(e.ID, false), s.path(e.ID, true), filepath.Join(dir, "index.json")} {
		info, err := os.Stat(path)
		if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
			t.Errorf("private file %s: %v", path, err)
		}
	}
}

func TestHistoryRetentionDeleteAndClear(t *testing.T) {
	s := New(t.TempDir())
	img := picture()
	var saved []Entry
	for range 4 {
		e, err := s.Add(img, 1, "复制", 3)
		if err != nil {
			t.Fatal(err)
		}
		saved = append(saved, e)
	}
	entries, _ := s.List()
	if len(entries) != 3 || entries[0].ID != saved[3].ID || entries[2].ID != saved[1].ID {
		t.Fatalf("retention order = %+v", entries)
	}
	if _, err := os.Stat(s.path(saved[0].ID, false)); !errors.Is(err, os.ErrNotExist) {
		t.Error("evicted image is still on disk")
	}
	if err := s.Trim(1); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(saved[3].ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Read(saved[3].ID); !errors.Is(err, os.ErrNotExist) {
		t.Error("deleted image is readable")
	}
	if _, err := s.Add(img, 1, "复制", 0); err != nil {
		t.Fatal(err)
	}
	entries, _ = s.List()
	if len(entries) != 0 {
		t.Error("disabled history recorded an image")
	}
	if _, err := s.Add(img, 1, "保存", 20); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(s.dir)
	if len(files) != 1 || files[0].Name() != "index.json" {
		t.Errorf("clear left image files: %v", files)
	}
}

func TestHistoryByteLimit(t *testing.T) {
	// Independent sizes make a full image plus thumbnail count toward the cap.
	entries := []Entry{{Bytes: 100 << 20}, {Bytes: 100 << 20}, {Bytes: 57 << 20}}
	keep, removed := retained(entries, 500)
	if len(keep) != 2 || len(removed) != 1 {
		t.Fatalf("256 MiB cap kept %d, removed %d", len(keep), len(removed))
	}
	entries[2].Bytes = 56 << 20
	keep, removed = retained(entries, 500)
	if len(keep) != 3 || len(removed) != 0 {
		t.Fatal("exactly 256 MiB should fit")
	}
}

func TestHistoryCorruptIndexIsPreserved(t *testing.T) {
	for _, data := range []string{`{"version":`, `{"version":2}`, `{"version":1,"entries":[{"id":"../../outside","width":1,"height":1,"scale":1,"bytes":10}]}`} {
		s := New(t.TempDir())
		path := filepath.Join(s.dir, "index.json")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Add(picture(), 1, "复制", 100); err == nil {
			t.Error("corrupt index was overwritten")
		}
		if err := s.Clear(); err == nil {
			t.Error("clear accepted a corrupt index")
		}
		actual, _ := os.ReadFile(path)
		if string(actual) != data {
			t.Error("corrupt index was changed")
		}
	}
}

func TestHistoryConcurrentCaptures(t *testing.T) {
	s := New(t.TempDir())
	img := picture()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := s.Add(img, 2, "复制", 20); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	entries, err := s.List()
	if err != nil || len(entries) != 8 {
		t.Fatalf("concurrent captures: %d, %v", len(entries), err)
	}
}

func TestHistoryProjectFavoriteAndLegacyPNG(t *testing.T) {
	store := New(t.TempDir())
	legacy, err := store.Add(picture(), 1, "复制", 5)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"Version":1}`)
	saved, err := store.AddProject(picture(), 2, "再编辑", 5, data, false)
	if err != nil || !saved.Project || saved.Bytes != legacy.Bytes+int64(len(data)) {
		t.Fatalf("attachment not counted: %+v, %v", saved, err)
	}
	if _, err := store.ReadProject(legacy.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy entry reported an attachment: %v", err)
	}
	if err := store.SetFavorite(saved.ID, true); err != nil {
		t.Fatal(err)
	}
	newer, err := store.Add(picture(), 1, "保存", 2)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := store.List()
	if err != nil || len(entries) != 2 || entries[0].ID != newer.ID || !entries[1].Favorite || entries[1].ID != saved.ID {
		t.Fatalf("favorite was not retained alongside newest: %+v, %v", entries, err)
	}
	if got, err := store.ReadProject(saved.ID); string(got) != string(data) || err != nil {
		t.Fatalf("project read: %q, %v", got, err)
	}
	if err := store.Delete(saved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.projectPath(saved.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("deleted entry left its attachment: %v", err)
	}
}

func TestHistoryKeepsBeautifiedFlag(t *testing.T) {
	dir := t.TempDir()
	store := New(dir)
	saved, err := store.AddProject(picture(), 2, "复制", 5, nil, true)
	if err != nil || !saved.Beautified || saved.Project || saved.Bytes <= 0 {
		t.Fatalf("beautified entry = %+v, %v", saved, err)
	}
	entries, err := New(dir).List()
	if err != nil || len(entries) != 1 || !entries[0].Beautified {
		t.Fatalf("beautified flag was not persisted: %+v, %v", entries, err)
	}
}

func TestHistoryJPEGThumbLegacyPNGCompatAndReuseEncoded(t *testing.T) {
	dir := t.TempDir()
	store := New(dir)
	img := picture()

	preEncoded, err := encode(img)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := store.AddProjectEncoded(img, preEncoded, 2, "保存", 5, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.path(entry.ID, true)); err != nil {
		t.Fatalf("expected .thumb.jpg to exist: %v", err)
	}
	gotData, _, err := store.Read(entry.ID)
	if err != nil || string(gotData) != string(preEncoded) {
		t.Fatal("AddProjectEncoded did not preserve pre-encoded PNG bytes")
	}
	thumb, err := store.ReadThumbnail(entry.ID)
	if err != nil || thumb.Bounds().Size() != image.Pt(225, 150) {
		t.Fatalf("ReadThumbnail(.thumb.jpg) = %v, %v", thumb, err)
	}

	// Simulate legacy entry with only .thumb.png (no .thumb.jpg).
	if err := os.Remove(store.path(entry.ID, true)); err != nil {
		t.Fatal(err)
	}
	pngThumb, err := encode(thumbnail(img))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.legacyThumbPath(entry.ID), pngThumb, 0o600); err != nil {
		t.Fatal(err)
	}
	legacyImg, err := store.ReadThumbnail(entry.ID)
	if err != nil || legacyImg.Bounds().Size() != image.Pt(225, 150) {
		t.Fatalf("ReadThumbnail(legacy .thumb.png) = %v, %v", legacyImg, err)
	}
	if err := store.Delete(entry.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.legacyThumbPath(entry.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Delete left legacy .thumb.png behind: %v", err)
	}
}
