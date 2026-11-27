//go:build !darwin

package main

import "errors"

func printPDF([]byte) error { return errors.New("打印仅支持 macOS") }
