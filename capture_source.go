//go:build !e2e

package main

import "snipaste/internal/screen"

func captureScreens(options screen.Options) ([]screen.Shot, error) { return screen.CaptureAll(options) }
