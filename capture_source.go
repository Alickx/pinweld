//go:build !e2e

package main

import "snipaste/internal/screen"

func capturePermitted() bool                 { return screen.Authorized() }
func captureScreens() ([]screen.Shot, error) { return screen.CaptureAll() }
