package cmd

// A NOW line's text, given in the command or in a file: a harness's deny
// rule reads a command's whole text, so a line that only names a forbidden command is written from a
// file. Both ways pass the same checks, since a run log is pushed.

import (
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/birdtable/skein/internal/kernel/redact"
)

// nowText is o's line, trimmed, or why it can't be written, which never
// repeats it.
func nowText(o LogNowOptions) (text, why string) {
	text = o.Text
	if o.BodyFile != "" {
		if strings.TrimSpace(o.Text) != "" {
			return "", "give the line as text or with --body-file, not both"
		}
		if text, why = nowFile(o.BodyFile, os.Stdin); why != "" {
			return "", why
		}
	}
	text = strings.TrimSpace(text)
	switch {
	case text == "" && o.BodyFile != "":
		return "", "the line's file is empty: a NOW line is one line of text"
	case text == "" || strings.ContainsAny(text, "\r\n"):
		return "", "a NOW line is one line of text: give what you are doing, citing a ticket, a sha or a decision"
	case len(text) > maxNowLine:
		return "", "a NOW line holds at most " + strconv.Itoa(maxNowLine) + " bytes: it is a pointer, not a report"
	case !utf8.ValidString(text) || strings.ContainsRune(text, 0):
		return "", "a NOW line is UTF-8 text, and this is not"
	}
	if hits := redact.Scan(text); len(hits) > 0 {
		return "", "the line holds what looks like a secret (" + hits[0].Rule + "), and a run log is pushed, so nothing was written"
	}
	return text, ""
}

// nowFile is what the file at path holds, or stdin for "-", without the
// byte order mark Windows' editors lead with, or why it was not read.
func nowFile(path string, stdin io.Reader) (text, why string) {
	r := stdin
	if path != "-" {
		f, err := os.Open(path) //nolint:gosec // the file is the caller's to name
		if err != nil {
			return "", "could not read the line's file: " + err.Error()
		}
		defer func() { _ = f.Close() }() //nolint:errcheck // a read; its close says nothing the read did not
		r = f
	}
	// past maxNowLine by more than a mark and a line's end, so a file over
	// the limit is told from one at it
	b, err := io.ReadAll(io.LimitReader(r, maxNowLine+16))
	if err != nil {
		return "", "could not read the line's file: " + err.Error()
	}
	return strings.TrimPrefix(string(b), "\ufeff"), ""
}
