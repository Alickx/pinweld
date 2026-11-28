// Command pinweld captures the screen, lets the user pick a region and draw
// on it, and puts the result on the clipboard, in a file or on the screen as
// a pinned picture welded above other windows.
package main

import (
	"log"

	"pinweld/internal/app"
)

func main() {
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
