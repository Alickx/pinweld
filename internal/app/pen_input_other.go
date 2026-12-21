//go:build !windows || (!amd64 && !arm64)

package app

func bindTabletInput(*overlay) func() { return nil }
