//go:build !e2e

package main

import "github.com/egoist/mygo"

func contentSavePath(win *mygo.Window, dir, ext string) (string, error) {
	return contentSaveDialog(win, dir, ext)
}
