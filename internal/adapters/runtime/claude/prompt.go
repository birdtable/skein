package claude

import (
	"strings"
	"unicode"

	"github.com/birdtable/go-console/shell"
)

// oneLine is a prompt as one line every launcher's shell line can carry
// (#3522): a tab, a newline and a carriage return become a space, a run of
// spaces is one, and a rune go-console's shell.Quote refuses as hidden (a
// control, a zero-width or format rune, a mark that would draw over a space)
// is dropped. The wake's held notes are text an agent wrote, and one odd rune
// in one note must never stop the session it wakes; each note still opens
// with inbox.NoteMark, so the notes stay apart on one line.
func oneLine(s string) string {
	var b strings.Builder
	var prev rune
	for _, r := range s {
		if r == '\t' || r == '\n' || r == '\r' || r == ' ' || unicode.Is(unicode.Zs, r) {
			if prev != ' ' && prev != 0 {
				b.WriteByte(' ')
				prev = ' '
			}
			continue
		}
		if shell.Invisible(r) || (prev == 0 || prev == ' ') && overdraws(r) {
			continue
		}
		b.WriteRune(r)
		prev = r
	}
	return strings.TrimSpace(b.String())
}

// overdraws is a rune shell.Quote refuses at the start of a word or after a
// space, where it draws over the quote or the space: a mark, or a Hangul
// medial or final jamo.
func overdraws(r rune) bool {
	return unicode.In(r, unicode.M, unicode.Other_Grapheme_Extend) || r >= 0x1161 && r <= 0x11FF || r >= 0xD7B0 && r <= 0xD7FF
}
