package cmd

// The words a NOW line's write ends on, for the worker's closing: written,
// not supported, kept on the machine, or not written.

import (
	"errors"

	"github.com/birdtable/skein/internal/app/nowline"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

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
