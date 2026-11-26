// Command snipaste captures the screen, lets the user pick a region and draw
// on it, and puts the result on the clipboard, in a file or on the screen as
// a pinned picture, in the manner of Snipaste.
package main

import (
	"log"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
