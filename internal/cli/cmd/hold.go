package cmd

// hold: the phase file's push holds, read fresh. Bare, it lists them, so a
// held agent reads who holds its push, until what and why, and asks nobody.
// Given a scope it prints a new hold's entry, and lift the entry to take
// out: skein writes no phase file, and nothing here writes anything.

import (
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// HoldOptions are hold's arguments: a new hold's scope, branch pattern,
// owner, condition and reason, or the id of the hold to lift.
type HoldOptions struct {
	File                                string
	Scope, Branch, Owner, Until, Reason string
	Lift                                string
}

// Hold lists the push holds, prints a new one's entry, or says which to lift.
func Hold(d paths.Dirs, o HoldOptions) int {
	f, code := load(d, o.File)
	if f == nil {
		return code
	}
	now := fleetNow()
	if o.Scope != "" {
		h, err := lifecycle.NewHold(f, o.Scope, o.Branch, o.Owner, o.Until, o.Reason, now)
		if err != nil {
			return ending.As(ending.Usage, ui.Die("%v", err))
		}
		con.Info("add this entry to the holds of %s:", lifecycle.PhaseFileOf(f))
		con.Info("%s", h.Entry())
		return ui.End(ui.NeedsYou("printed, nothing written: skein writes no phase file", names.Expand(names.Tool+" {hold}")))
	}
	holds, _, err := lifecycle.HoldsNow(rootCtx(), f, d, now, phaseSource)
	if errors.Is(err, lifecycle.ErrNoPhase) {
		return ending.As(ending.NotReady, ui.Die("%v", err))
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("the phase file could not be read, so the holds are unread: %v", err))
	}
	if o.Lift != "" {
		h, ok := lifecycle.HoldByID(holds, o.Lift)
		if !ok {
			return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s holds no hold %s: %s lists the holds", lifecycle.PhaseFileOf(f), o.Lift, names.Expand(names.Tool+" {hold}")))))
		}
		con.Info("take this entry out of the holds of %s:", lifecycle.PhaseFileOf(f))
		con.Info("%s", h.Entry())
		return ui.End(ui.Done("printed, nothing written: once it is out, the watch wakes each agent " + h.ID + " refused"))
	}
	for _, h := range holds {
		con.Info("%s", h.Line())
	}
	if len(holds) == 0 {
		return ui.End(ui.Done("no push is held, in " + lifecycle.PhaseFileOf(f)))
	}
	return ui.End(ui.Done(fmt.Sprintf("%s, in %s", plural(len(holds), "hold", "holds"), lifecycle.PhaseFileOf(f))))
}
