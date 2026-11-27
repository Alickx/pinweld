//go:build !darwin

package main

import "errors"

func printPDF([]byte) error { return errors.New("系统打印仅支持 macOS") }
