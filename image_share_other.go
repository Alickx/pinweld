//go:build !darwin

package main

import "errors"

func shareLocalFile(string) error { return errors.New("AirDrop 仅在 macOS 可用") }
