package loop

import (
	"fmt"
	"io"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// NoteBody is a long note's text read from r, the file the sender named or
// stdin, trimmed, at most most bytes: a brief, never a log. The caller
// opens the file, so this package touches none.
func NoteBody(r io.Reader, most int) (string, error) {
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
