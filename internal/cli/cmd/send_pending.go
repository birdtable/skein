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
// run starts nothing: it plans with the note it would post alone (held and
// gone are zero), and the Engine's start is said once, by the wake before.
func pendingRead(err error, name string, more int, held, gone *int) int {
	switch {
	case err == nil:
		return 0
	case more > 0 && con.DryRun() && errors.Is(err, spec.ErrEngineDown):
		*held, *gone = 0, 0
		return 0
	}
	return ending.As(ending.Failed, ui.Die("could not read %s's inbox: %v", name, err))
}
