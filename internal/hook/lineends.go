package hook

import (
	"strings"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What lineEndsDeny refuses a call with.
const (
	lineEnds      = "skein: end lines with LF alone"
	controlEscape = "skein: write the text without a control escape"
)

// escapedEnds are the ASCII characters that make \c in $'...' a control
// escape for a tab, a line feed, a carriage return or a NUL.
const escapedEnds = "iI)\tjJ*\nmM-@ `"

// lineEndsDeny is why in is refused for its line ends, "" when it is not: a
// shell line, Bash's or Monitor's, that holds a carriage return, whose text
// was not read, or that writes one of escapedEnds as a control escape. It is
// asked before every guard.
func lineEndsDeny(in spec.Event) string {
	switch {
	case !guard.ReadsLine(in.Tool):
		return ""
	case !in.CommandRead || strings.Contains(in.Command, "\r"):
		return lineEnds
	case escapesAnEnd(in.Command), escapesAnEnd(strings.ReplaceAll(in.Command, "\\\n", "")): // as written, and with its lines joined
		return controlEscape
	}
	return ""
}

// escapesAnEnd is whether line holds $' and, anywhere, \c before one of
// escapedEnds or a character outside ASCII. It reads no quoting, so it may
// refuse a line that escapes nothing.
func escapesAnEnd(line string) bool {
	if !strings.Contains(line, "$'") {
		return false
	}
	for _, after := range strings.Split(line, `\c`)[1:] {
		r, size := utf8.DecodeRuneInString(after)
		if size > 0 && (r >= utf8.RuneSelf || strings.ContainsRune(escapedEnds, r)) {
			return true
		}
	}
	return false
}
