package shell

import (
	"github.com/atotto/clipboard"
	"github.com/muesli/termenv"
)

// pbcopy and xclip are missing on many servers, so a failure falls back to the OSC 52
// terminal escape sequence, which also works over SSH.
var WriteClipboard = func(text string) error {
	if err := clipboard.WriteAll(text); err != nil {
		termenv.DefaultOutput().Copy(text)
	}
	return nil
}
