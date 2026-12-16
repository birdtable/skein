package cmd

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// pendingRead is wake's end of its read of name's held notes, err: 0 where
// it holds, and the exit code of the refusal where it does not. A dry send
// with the Engine down reads no inbox, since the Engine keeps it and a dry
// run starts nothing: it plans with the note it would post alone (held is
// zero), and the Engine's start is said once, by the wake before. A send
// whose note is posted (posted) wakes for that note when the read fails,
// saying why it could not count the rest: the note is in the inbox, and a
// read that failed, a database at its memory bound among them, never keeps
// it from the agent.
func pendingRead(err error, name string, more int, posted bool, held *int) int {
	switch {
	case err == nil:
		return 0
	case more > 0 && con.DryRun() && errors.Is(err, spec.ErrEngineDown):
		*held = 0
		return 0
	case posted:
		ui.Warn("could not count what else is held for %s, so it is woken for the note just posted: %v", name, err)
		*held = 1
		return 0
	}
	return ending.As(ending.Failed, ui.Die("could not read %s's inbox: %v", name, err))
}
