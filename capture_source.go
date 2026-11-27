//go:build !e2e

package main

import "snipaste/internal/screen"

func captureScreens() ([]screen.Shot, error) { return screen.CaptureAll() }
