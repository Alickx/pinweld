package app

import (
	"bytes"
	"errors"
	"image"
	_ "image/gif"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	_ "golang.org/x/image/webp"
	"pinweld/internal/platform"
)

const transferLimit = 128 << 20

var imageDrop = transfer.DropOptions{Formats: []transfer.Format{transfer.FileList, transfer.URIList, transfer.PNG}}
var imageExtensions = []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "bmp", "tif", "tiff", "webp"}}}

type imageTransfer struct {
	png  []byte
	path string
	drag transfer.Data
}

var transferMu sync.Mutex

func prepareImageTransfer(img *image.RGBA) (imageTransfer, error) {
	data, err := encodePNG(img)
	if err != nil {
		return imageTransfer{}, err
	}
	out := imageTransfer{png: data, drag: transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data)))}
	var dir string
	if _, testing := os.LookupEnv("SNIPASTE_DATA_DIR"); testing && mygo.IsDev() {
		dir, err = dataDir()
		if err != nil {
			return out, err
		}
		dir = filepath.Join(dir, "transfers")
	} else {
		root, err := os.UserCacheDir()
		if err != nil {
			return out, err
		}
		dir = filepath.Join(root, "Pinweld", "Transfers")
	}
	transferMu.Lock()
	defer transferMu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return out, err
	}
	now := time.Now()
	files, err := os.ReadDir(dir)
	if err != nil {
		return out, err
	}
	var total int64
	for _, file := range files {
		if (!strings.HasPrefix(file.Name(), "Pinweld_") && !strings.HasPrefix(file.Name(), "Snipaste_")) || !strings.HasSuffix(file.Name(), ".png") || !file.Type().IsRegular() {
			continue
		}
		if info, err := file.Info(); err == nil {
			if now.Sub(info.ModTime()) <= 24*time.Hour || os.Remove(filepath.Join(dir, file.Name())) != nil {
				total += info.Size()
			}
		}
	}
	if total+int64(len(data)) > 256<<20 {
		return out, errors.New("临时传输空间已满，请先保存为本地文件")
	}
	file, err := os.CreateTemp(dir, "Pinweld_"+now.Format("2006-01-02_15-04-05")+"_*.png")
	if err != nil {
		return out, err
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return out, err
	}
	out.path = file.Name()
	filesData, err := transfer.FileData(out.path)
	if err != nil {
		return out, err
	}
	uri, err := filesData.Items()[0].Read(transfer.FileList)
	if err == nil {
		out.drag = transfer.New(transfer.NewItem(transfer.Bytes(transfer.FileList, uri), transfer.Bytes(transfer.URIList, uri), transfer.Bytes(transfer.PNG, data)))
	}
	return out, err
}

func (a *app) copyTransfer(data imageTransfer, file bool) bool {
	var err error
	if file {
		if data.path == "" {
			return false
		}
		err = mygo.Clipboard.WriteFiles(data.path)
	} else {
		if len(data.png) == 0 {
			return false
		}
		err = mygo.Clipboard.WriteImage(data.png)
	}
	if err != nil {
		a.notify("复制失败", err.Error())
		return false
	}
	go mygo.Clipboard.Flush()
	return true
}

func readImage(reader io.ReadSeeker, maxPixels int) (*image.RGBA, error) {
	config, _, err := image.DecodeConfig(reader)
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > 32768 || config.Height > 32768 ||
		int64(config.Width)*int64(config.Height) > int64(maxPixels) {
		return nil, errors.New("图片超过可用像素上限")
	}
	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(io.LimitReader(reader, transferLimit))
	if err != nil {
		return nil, err
	}
	return toRGBA(img), nil
}

func readImageFile(path string, maxPixels int) (*image.RGBA, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > transferLimit {
		return nil, errors.New("只能导入 128 MB 以内的本地图片文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readImage(file, maxPixels)
}

func readImageDrop(data transfer.Data, limit, pixels int) ([]*image.RGBA, error) {
	var images []*image.RGBA
	for _, item := range data.Items() {
		if len(images) >= limit {
			return nil, errors.New("拖入的图片数量超出上限")
		}
		local, _ := transfer.New(item).Files()
		if len(local) > 0 {
			for _, path := range local {
				if len(images) >= limit {
					return nil, errors.New("拖入的图片数量超出上限")
				}
				img, err := readImageFile(path, pixels)
				if err != nil {
					return nil, err
				}
				pixels -= img.Rect.Dx() * img.Rect.Dy()
				images = append(images, img)
			}
			continue
		}
		if raw, err := item.Read(transfer.PNG); err == nil && len(raw) <= transferLimit {
			img, err := readImage(bytes.NewReader(raw), pixels)
			if err != nil {
				return nil, err
			}
			pixels -= img.Rect.Dx() * img.Rect.Dy()
			images = append(images, img)
		}
	}
	if len(images) == 0 {
		return nil, errors.New("拖放内容没有本地图片")
	}
	return images, nil
}

func (a *app) shareTransfer(data imageTransfer) {
	if data.path != "" {
		if err := platform.ShareFile(data.path); err != nil {
			a.notify("AirDrop 不可用", err.Error())
		}
	}
}
