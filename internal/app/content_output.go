//go:build !e2e

package app

import "github.com/egoist/mygo"

func contentSavePath(win *mygo.Window, dir, ext string) (string, error) {
	return contentSaveDialog(win, dir, ext)
}
