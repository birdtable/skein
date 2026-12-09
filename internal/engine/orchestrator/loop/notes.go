package loop

import (
	"fmt"
	"io"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// NoteBody is a long note's text from the file at path, opened by open, or
// from stdin for "-", trimmed, at most most bytes: a brief, never a log. The
// caller hands in open, so this package touches no file itself.
func NoteBody[F io.ReadCloser](path string, stdin io.Reader, open func(string) (F, error), most int) (string, error) {
	r := stdin
	if path != "-" {
		f, err := open(path)
		if err != nil {
			return "", fmt.Errorf("could not read the note's file: %w", err)
		}
		defer func() { _ = f.Close() }() //nolint:errcheck // a read; its close says nothing the read did not
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(most)+1))
	switch {
	case err != nil:
		return "", fmt.Errorf("could not read the note's file: %w", err)
	case len(b) > most:
		return "", fmt.Errorf("the note's file holds more than %d bytes: a note is a brief, not a log", most)
	}
	return strings.TrimSpace(string(b)), nil
}

// NoteTicket is the ticket a note is about: the one flag names, else the
// first in text. bad says flag names none.
func NoteTicket(flag, text string) (ticket string, bad bool) {
	if flag == "" {
		return spec.TicketOf(text), false
	}
	t, ok := spec.TicketRef(flag)
	return t, !ok
}
