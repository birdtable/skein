package cmd

// The words a NOW line's write ends on, for the worker's closing: written,
// not supported, kept on the machine, or not written; and the command's own
// where no worker took the line.

import (
	"errors"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// nowHeld keeps a's line for r's next writer, no worker having taken it for
// why, and says so: exit 0, since the line is not lost. One that can't be
// kept is refused, not ready.
func nowHeld(r nowline.Runs, a nowline.Ask, why string) int {
	l, err := nowline.Hold(r, a, why)
	if err != nil {
		return ending.As(ending.NotReady, ui.End(ui.Refused("the line was not written: "+why+"; and it could not be kept: "+err.Error())))
	}
	return ui.End(ui.NeedsYou("held, not written: "+why+". It is kept on this machine and written once a worker of the fleet runs; don't send it again: "+l.Text, ""))
}

// nowWritten is the exit code of l's write to r's repo, which made commit
// or failed with err, its words told to w.
func nowWritten(w *acting, r nowline.Runs, l nowline.Line, commit string, err error) int {
	switch {
	case errors.Is(err, spec.ErrNotBuilt):
		return ending.As(ending.Failed, closedTo(w, ui.Refused("the forge "+r.Repo+" is on does not write a run log: not supported, and nothing was written")))
	case errors.Is(err, nowline.ErrKept):
		return closedTo(w, ui.NeedsYou("kept, not lost: "+r.Repo+" would not take the line, and the next skein log now writes it first", ""))
	case errors.Is(err, nowline.ErrStuck):
		return closedTo(w, ui.NeedsYou(err.Error()+"; the line is kept and written with the others", ""))
	case err != nil:
		return ending.As(ending.Failed, closedTo(w, ui.Refused("the line was not written: "+err.Error())))
	}
	return closedTo(w, ui.Done(l.Said(commit)))
}
