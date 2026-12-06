package lifecycle

import (
	"fmt"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A note sent to an agent between its start and its session's bind waits
// in its inbox: the session watches the inbox only from its
// bind, so a nudge before then changes no file it watches. The hook's
// second SessionStart entry delivers what is held at the bind, once, past
// what the start's first prompt carried, so the note is held, never lost
// and never refused. What a sender and status say of it is UntilBind.

// UntilBind is note, or, for an agent whose session is starting with notes
// held, that they wait for its bind: st is its state, and held reads how
// many wait, only when st is starting. An inbox that can't be read says so,
// never 0.
func UntilBind(st, note string, held func() (int, error)) string {
	if st != string(contract.Starting) || held == nil {
		return note
	}
	n, err := held()
	switch {
	case err != nil:
		return "its held notes could not be read (" + err.Error() + "); its session's bind delivers what is held then"
	case n <= 0:
		return note
	case n == 1:
		return "1 note held until its session binds, which delivers it"
	}
	return fmt.Sprintf("%d notes held until its session binds, which delivers them", n)
}

// Held is how many notes wait in agent's inbox, not yet delivered: the one
// read UntilBind and HeldNotes are handed, so the surface reads no inbox.
func Held(dirs paths.Dirs, project, agent string) (int, error) {
	in, err := spec.WiredInbox()
	if err != nil {
		return 0, err
	}
	return in.Pending(dirs.State, project, agent)
}

// HeldNotes is what an agent's inbox holds, in the words status gives a
// session held outside skein: none, how many, or that it could not be read,
// never 0 for unread.
func HeldNotes(dirs paths.Dirs, project, agent string) string {
	switch n, err := Held(dirs, project, agent); {
	case err != nil:
		return "held notes unread"
	case n == 0:
		return "no notes held"
	case n == 1:
		return "1 note held"
	default:
		return fmt.Sprintf("%d notes held", n)
	}
}
