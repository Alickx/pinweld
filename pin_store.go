package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"snipaste/internal/fileutil"
)

const (
	defaultPinGroup = "默认分组"
	pinGroupLimit   = 32
	pinCountLimit   = 100
	pinPixelLimit   = 100_000_000
	pinIndexLimit   = 16 << 20
)

type pinRecord struct {
	ID, Asset, Group            string
	X, Y                        int
	Zoom                        float32
	Opacity                     float64
	Hidden, OnTop, Passthrough  bool
	NoHighlight, Gray, Inverted bool
	Text                        string `json:",omitempty"`
}

type pinIndex struct {
	Version int
	Groups  []string
	Active  string
	Pins    []pinRecord
}

type pinStore struct {
	dir     string
	mu      sync.Mutex
	version atomic.Uint64
}

type restoredPin struct {
	record pinRecord
	source *image.RGBA
	image  *image.RGBA
}

func validPinGroup(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && utf8.RuneCountInString(name) <= 24 &&
		!strings.ContainsFunc(name, unicode.IsControl)
}

func hasPinGroup(groups []string, name string) bool {
	return slices.ContainsFunc(groups, func(group string) bool { return strings.EqualFold(group, name) })
}

func validPinID(id string) bool {
	return len(id) == 26 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func (index pinIndex) validate() error {
	if index.Version != 1 || len(index.Groups) == 0 || len(index.Groups) > pinGroupLimit ||
		index.Groups[0] != defaultPinGroup || !slices.Contains(index.Groups, index.Active) || len(index.Pins) > pinCountLimit {
		return errors.New("贴图工作区版本或分组无效")
	}
	for position, group := range index.Groups {
		if !validPinGroup(group) || hasPinGroup(index.Groups[:position], group) {
			return errors.New("贴图分组名称无效或重复")
		}
	}
	ids := map[string]bool{}
	assets := map[string]bool{}
	for _, entry := range index.Pins {
		if !validPinID(entry.ID) || !validPinID(entry.Asset) || ids[entry.ID] || assets[entry.Asset] ||
			!slices.Contains(index.Groups, entry.Group) || entry.X < -100000 || entry.X > 100000 ||
			entry.Y < -100000 || entry.Y > 100000 || math.IsNaN(float64(entry.Zoom)) || entry.Zoom < minPinZoom ||
			entry.Zoom > 8 || math.IsNaN(entry.Opacity) || entry.Opacity < 0.2 || entry.Opacity > 1 || len(entry.Text) > pinTextSaveLimit {
			return errors.New("贴图记录无效")
		}
		ids[entry.ID], assets[entry.Asset] = true, true
	}
	return nil
}

func (s *pinStore) load() (pinIndex, []restoredPin, error) {
	file, err := os.Open(filepath.Join(s.dir, "index.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return pinIndex{Version: 1, Groups: []string{defaultPinGroup}, Active: defaultPinGroup}, nil, nil
	}
	if err != nil {
		return pinIndex{}, nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, pinIndexLimit+1))
	if err != nil {
		return pinIndex{}, nil, err
	}
	if len(data) > pinIndexLimit {
		return pinIndex{}, nil, errors.New("贴图索引过大")
	}
	var index pinIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return pinIndex{}, nil, err
	}
	if err := index.validate(); err != nil {
		return pinIndex{}, nil, err
	}
	remaining := pinPixelLimit
	restored := make([]restoredPin, 0, len(index.Pins))
	for _, entry := range index.Pins {
		source, err := readPinAsset(s.assetPath(entry.Asset), min(imagePixelLimit, remaining))
		if err != nil {
			return pinIndex{}, nil, fmt.Errorf("读取贴图 %s：%w", entry.ID, err)
		}
		remaining -= source.Bounds().Dx() * source.Bounds().Dy()
		restored = append(restored, restoredPin{record: entry, source: source, image: filterPin(source, entry.Gray, entry.Inverted)})
	}
	return index, restored, nil
}

func readPinAsset(path string, budget int) (*image.RGBA, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readProjectPixels(file, budget)
}

func (s *pinStore) assetPath(asset string) string {
	return filepath.Join(s.dir, "images", asset+".png")
}

func (s *pinStore) save(index pinIndex, sources map[string]*image.RGBA) error {
	if err := index.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(index)
	if err != nil {
		return err
	}
	if len(data) > pinIndexLimit {
		return errors.New("贴图索引过大")
	}
	dir := filepath.Join(s.dir, "images")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	keep := make(map[string]bool, len(index.Pins))
	for _, entry := range index.Pins {
		keep[entry.Asset] = true
		path := s.assetPath(entry.Asset)
		if _, err := os.Stat(path); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		img := sources[entry.Asset]
		if img == nil {
			return errors.New("缺少贴图图像")
		}
		pixels, err := encodeProjectPixels(img)
		if err != nil {
			return err
		}
		if err := fileutil.WriteFile(path, pixels, 0o600); err != nil {
			return err
		}
	}
	if err := fileutil.WriteFile(filepath.Join(s.dir, "index.json"), data, 0o600); err != nil {
		return err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, file := range files {
		asset, ok := strings.CutSuffix(file.Name(), ".png")
		if ok && !file.IsDir() && validPinID(asset) && !keep[asset] {
			if err := os.Remove(s.assetPath(asset)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}
