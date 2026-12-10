package lifecycle

import (
	"strconv"
	"strings"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Taken is what came of a nudge once send's wait is over, notes in words:
// delivered where agent's inbox reads empty (its hook took them), waiting
// where it still holds them, and neither where it could not be read.
func Taken(dirs paths.Dirs, project, agent, notes string) string {
	switch n, err := Held(dirs, project, agent); {
	case err != nil:
		return notes + " handed to its hook; whether its session took it is unread: " + err.Error()
	case n == 0:
		return "delivered to " + agent + ": its hook took " + notes
	}
	return "waiting in " + agent + "'s inbox (not read yet): " + notes + " handed to its hook"
}

// WithWaiting is note with how many notes wait in agent's inbox, not read
// yet: none adds nothing, and an inbox that can't be read adds nothing here,
// since HeldFor says so (never 0).
func WithWaiting(note string, dirs paths.Dirs, project, agent string) string {
	n, err := Held(dirs, project, agent)
	if err != nil || n == 0 {
		return note
	}
	w := strconv.Itoa(n) + " notes waiting (not read yet)"
	if n == 1 {
		w = "1 note waiting (not read yet)"
	}
	return strings.TrimPrefix(note+"; "+w, "; ")
}
