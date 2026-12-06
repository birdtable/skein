package ui

// Printing a name somebody else chose.

import (
	"strconv"
	"strings"
	"unicode"
)

// Name renders a filename for display.
//
// A filename is not trusted text. On macOS and Linux it may hold a newline, a
// carriage return or an escape character, and printed raw it ends the line and
// writes the rest of itself as though this tool had said it: a file can add
// "done  filed 40,000 photographs" to a transcript, or colour and reposition
// what follows. Every place a name from outside the tool reaches the screen goes
// through this.
//
// Only the characters that cannot appear on a line are replaced, so an ordinary
// name with accents, emoji or spaces in it prints exactly as it is.
func Name(s string) string {
	if !needsEscaping(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case unicode.IsControl(r):
			// \x1b and friends. Quoted as their number rather than dropped, so
			// two names that differ only there still look different.
			b.WriteString(`\x` + strconv.FormatInt(int64(r), 16))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func needsEscaping(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
