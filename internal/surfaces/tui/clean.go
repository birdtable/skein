package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// clean is text with every escape sequence taken out (CSI, OSC, DCS and the rest, their
// payloads too) and then every control character but a newline and a tab: C0, DEL and C1,
// a carriage return among them, which would let a line overwrite the one before it. The
// Unicode marks that reorder text on screen go as well, so what is drawn reads in the
// order it was written.
func clean(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return -1
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return -1
		}
		return r
	}, ansi.Strip(text))
}
