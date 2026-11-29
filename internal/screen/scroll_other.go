//go:build !darwin

package screen

import "image"

func scrollAt(image.Point, int, int) error { return ErrUnsupported }
