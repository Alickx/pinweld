// Package history keeps bounded screenshot history on the local filesystem.
package history

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"golang.org/x/image/draw"
	"pinweld/internal/fileutil"
)

const (
	DefaultLimit = 100
	MaxLimit     = 500
	MaxBytes     = 256 << 20
)

var validID = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Entry describes the final, annotated pixels, rather than a whole desktop.
type Entry struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"createdAt"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	Scale      float64   `json:"scale"`
	Action     string    `json:"action"`
	Bytes      int64     `json:"bytes"`
	Project    bool      `json:"project,omitempty"`
	Beautified bool      `json:"beautified,omitempty"`
	Favorite   bool      `json:"favorite,omitempty"`
}

type manifest struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// Store serializes disk operations, including captures finishing while the
// history window deletes an older image. Construct one per data directory.
type Store struct {
	dir string
	mu  sync.Mutex
}

func New(dir string) *Store { return &Store{dir: dir} }

func (s *Store) load() ([]Entry, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, "index.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("读取历史索引：%w", err)
	}
	if m.Version != 1 || len(m.Entries) > MaxLimit {
		return nil, errors.New("截图历史索引版本或条目数无效")
	}
	seen := map[string]bool{}
	for _, e := range m.Entries {
		if !validID.MatchString(e.ID) || seen[e.ID] || e.Width < 1 || e.Height < 1 ||
			e.Bytes < 1 || e.Bytes > MaxBytes || e.Scale <= 0 || math.IsInf(e.Scale, 0) || math.IsNaN(e.Scale) {
			return nil, errors.New("截图历史索引包含无效条目")
		}
		seen[e.ID] = true
	}
	return m.Entries, nil
}

func (s *Store) commit(entries []Entry) error {
	data, err := json.MarshalIndent(manifest{Version: 1, Entries: entries}, "", "  ")
	if err != nil {
		return err
	}
	return fileutil.WriteFile(filepath.Join(s.dir, "index.json"), append(data, '\n'), 0o600)
}

func (s *Store) path(id string, thumb bool) string {
	if thumb {
		return filepath.Join(s.dir, id+".thumb.jpg")
	}
	return filepath.Join(s.dir, id+".png")
}

func (s *Store) legacyThumbPath(id string) string {
	return filepath.Join(s.dir, id+".thumb.png")
}

func (s *Store) removeFiles(entries []Entry) error {
	var errs []error
	for _, e := range entries {
		for _, p := range []string{s.path(e.ID, false), s.path(e.ID, true), s.legacyThumbPath(e.ID)} {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
		if e.Project {
			if err := os.Remove(s.projectPath(e.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func encode(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := png.Encode(&b, img)
	return b.Bytes(), err
}

func encodeThumb(img image.Image) ([]byte, error) {
	var b bytes.Buffer
	err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 82})
	return b.Bytes(), err
}

func thumbnail(img image.Image) image.Image {
	b := img.Bounds()
	ratio := min(240/float64(b.Dx()), 150/float64(b.Dy()), 1)
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(math.Round(float64(b.Dx())*ratio))), max(1, int(math.Round(float64(b.Dy())*ratio)))))
	// Composite over white so JPEG thumbnails of transparent images look clean.
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// Add writes an image and its thumbnail before publishing their index entry.
// It keeps the newest limit images, with at most 256 MiB of encoded pixels.
// A zero limit disables recording and leaves existing images available.
func (s *Store) Add(img image.Image, scale float64, action string, limit int) (Entry, error) {
	return s.AddProjectEncoded(img, nil, scale, action, limit, nil, false)
}

func (s *Store) AddProject(img image.Image, scale float64, action string, limit int, project []byte, beautified bool) (Entry, error) {
	return s.AddProjectEncoded(img, nil, scale, action, limit, project, beautified)
}

// AddProjectEncoded behaves like AddProject but reuses encodedPNG when the
// caller has already PNG-encoded img, avoiding redundant compression work.
func (s *Store) AddProjectEncoded(img image.Image, encodedPNG []byte, scale float64, action string, limit int, project []byte, beautified bool) (Entry, error) {
	if limit == 0 {
		return Entry{}, nil
	}
	if limit < 0 || limit > MaxLimit || img == nil || img.Bounds().Empty() {
		return Entry{}, errors.New("截图历史参数无效")
	}
	if scale <= 0 || math.IsInf(scale, 0) || math.IsNaN(scale) {
		scale = 1
	}
	e := Entry{CreatedAt: time.Now(), Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Scale: scale, Action: action, Beautified: beautified}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return Entry{}, err
	}
	e.ID = hex.EncodeToString(id)
	data := encodedPNG
	if len(data) == 0 {
		var err error
		data, err = encode(img)
		if err != nil {
			return Entry{}, err
		}
	}
	thumb, err := encodeThumb(thumbnail(img))
	if err != nil {
		return Entry{}, err
	}
	e.Project = len(project) > 0
	e.Bytes = int64(len(data) + len(thumb) + len(project))
	if e.Bytes > MaxBytes {
		return Entry{}, errors.New("图片超过截图历史的 256 MB 容量")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return Entry{}, err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return Entry{}, err
	}
	if err := fileutil.WriteFile(s.path(e.ID, false), data, 0o600); err != nil {
		return Entry{}, err
	}
	if err := fileutil.WriteFile(s.path(e.ID, true), thumb, 0o600); err != nil {
		_ = s.removeFiles([]Entry{e})
		return Entry{}, err
	}
	if e.Project {
		if err := fileutil.WriteFile(s.projectPath(e.ID), project, 0o600); err != nil {
			_ = s.removeFiles([]Entry{e})
			return Entry{}, err
		}
	}
	entries = append(entries, e)
	slices.SortFunc(entries, func(a, b Entry) int { return b.CreatedAt.Compare(a.CreatedAt) })
	keep, removed := retained(entries, limit)
	if err := s.commit(keep); err != nil {
		_ = s.removeFiles([]Entry{e})
		return Entry{}, err
	}
	if !slices.ContainsFunc(keep, func(entry Entry) bool { return entry.ID == e.ID }) {
		return Entry{}, errors.Join(errors.New("历史空间已被收藏占用，请取消收藏或调整保留数量"), s.removeFiles(removed))
	}
	return e, s.removeFiles(removed)
}

func retained(entries []Entry, limit int) ([]Entry, []Entry) {
	var total int64
	var keep, removed []Entry
	favorites := 0
	for _, e := range entries {
		if e.Favorite {
			favorites++
			total += e.Bytes
		}
	}
	full := false
	remaining := max(limit-favorites, 0)
	for _, e := range entries {
		if e.Favorite {
			keep = append(keep, e)
		} else if full || remaining == 0 || total+e.Bytes > MaxBytes {
			full = true
			removed = append(removed, e)
		} else {
			total += e.Bytes
			remaining--
			keep = append(keep, e)
		}
	}
	return keep, removed
}

func (s *Store) projectPath(id string) string { return filepath.Join(s.dir, id+".project.json") }

func (s *Store) ReadProject(id string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.ID == id && entry.Project {
			info, err := os.Stat(s.projectPath(id))
			if err != nil {
				return nil, err
			}
			if info.Size() > entry.Bytes {
				return nil, errors.New("截图工程大小超出索引记录")
			}
			return os.ReadFile(s.projectPath(id))
		}
	}
	return nil, os.ErrNotExist
}

func (s *Store) SetFavorite(id string, favorite bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return err
	}
	for index, entry := range entries {
		if entry.ID == id {
			entries[index].Favorite = favorite
			return s.commit(entries)
		}
	}
	return os.ErrNotExist
}

func (s *Store) List() ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) readThumbnailFile(id string) (image.Image, error) {
	if f, err := os.Open(s.path(id, true)); err == nil {
		img, decErr := jpeg.Decode(f)
		_ = f.Close()
		if decErr == nil {
			return img, nil
		}
	}
	// Backward compatibility with legacy .thumb.png thumbnails.
	f, err := os.Open(s.legacyThumbPath(id))
	if err != nil {
		return nil, err
	}
	img, decErr := png.Decode(f)
	_ = f.Close()
	return img, decErr
}

// ReadThumbnail decodes the thumbnail for a single history entry id.
func (s *Store) ReadThumbnail(id string) (image.Image, error) {
	if !validID.MatchString(id) {
		return nil, os.ErrNotExist
	}
	return s.readThumbnailFile(id)
}

// Snapshot loads only small thumbnails; a full image is decoded on selection.
func (s *Store) Snapshot() ([]Entry, map[string]image.Image, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return nil, nil, err
	}
	thumbs := make(map[string]image.Image, len(entries))
	for _, e := range entries {
		if img, err := s.readThumbnailFile(e.ID); err == nil {
			thumbs[e.ID] = img
		}
	}
	return entries, thumbs, nil
}

// Read checks membership before opening the image, and returns its original PNG.
func (s *Store) Read(id string) ([]byte, Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return nil, Entry{}, err
	}
	for _, e := range entries {
		if e.ID == id {
			data, err := os.ReadFile(s.path(id, false))
			return data, e, err
		}
	}
	return nil, Entry{}, os.ErrNotExist
}

// Delete removes the index entry first, so a failed index write preserves it.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return err
	}
	for i, e := range entries {
		if e.ID == id {
			if err := s.commit(slices.Delete(entries, i, i+1)); err != nil {
				return err
			}
			return s.removeFiles([]Entry{e})
		}
	}
	return os.ErrNotExist
}

func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	if err := s.commit(nil); err != nil {
		return err
	}
	return s.removeFiles(entries)
}

// Trim applies a reduced retention setting without waiting for another capture.
func (s *Store) Trim(limit int) error {
	if limit <= 0 || limit > MaxLimit {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := s.load()
	if err != nil {
		return err
	}
	keep, removed := retained(entries, limit)
	if len(removed) == 0 {
		return nil
	}
	if err := s.commit(keep); err != nil {
		return err
	}
	return s.removeFiles(removed)
}
