package cmd

// A send in a fleet whose loop the Engine runs: it ends once the note is
// stored. The loop's rounds wake an agent that is down, and pause and resume
// one whose hook takes nothing, so the send waits on neither, nor on the
// fleet's turn.

import (
	"cmp"
	"context"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// looped is whether the Engine runs rounds for fl. An answer that can't be
// had is no: the send then wakes the agent itself, as with no loop.
func (fl *crew) looped(ctx context.Context) bool {
	door := commandDoor(ctx, fl)
	if door == nil {
		return false
	}
	got, err := door.Fleets(ctx)
	if _, refused := got.Refused[fl.Roster.Project]; err != nil || refused || !engineKeeps(got.Fleets, rosterPath(fl.Roster)) {
		return false
	}
	held, err := heldKeeping(ctx, fl.Dirs.State, fl.Roster.Project)
	return err == nil && held == nil
}

// leftToLoop ends a send whose note to name is stored, in a fleet with a
// loop: the hook of a session that runs is nudged, and the ending says what
// the note waits on, never that it is delivered. ok is false where no round
// would wake name, which is then the send's to do.
func leftToLoop(ctx context.Context, fl *crew, name string) (code int, ok bool) {
	read := statusread.ReadEngine(ctx, true, statusread.AgentStatesOf(EngineReads, fl.Dirs.State, fl.Roster.Project))
	row := read.Of(name)
	runs := row != nil && row.State == spec.AgentRunning
	b, err := fl.reading().at.Bindings.Read(ctx, name)
	if !runs && err == nil && b.Source == SourceAdopt {
		return 0, false // a round leaves an imported agent that is down to its person
	}
	// a session the Engine's row does not have yet is nudged too
	if err := inbox.Nudge(ctx, fl.Dirs, fl.Roster.Project, name); err != nil {
		con.Info("could not nudge %s's inbox (%v): the fleet's next round does", name, err)
	}
	if runs {
		return ui.End(fl.whileRuns(ctx, name, b.SessionID)), true
	}
	if read.Unread != "" {
		return ui.End(ui.Done(fmt.Sprintf("%s; whether %s runs could not be read: %s", waitsIn(name), name, read.Unread))), true
	}
	why, person := fl.waitsOn(ctx, name)
	leftHeld(ctx, fl.Dirs, fl.Roster.Project, name, why)
	if person {
		return ui.End(ui.NeedsYou(waitsIn(name)+"; "+why, names.Expand(names.Tool+" {start} "+name))), true
	}
	return ui.End(ui.Done(waitsIn(name) + "; " + why)), true
}

// whileRuns ends a send to name, whose session runs. One whose last turn
// ended because its account was switched reads nothing until a person answers
// Claude Code's account dialog, whether or not its hook takes the note.
func (fl *crew) whileRuns(ctx context.Context, name, session string) ui.Ending {
	took := fmt.Sprintf("%s in %s's inbox: %s runs, and its hook takes it from there", notePosted, name, name)
	if session == "" {
		return ui.Done(took)
	}
	rows := statusread.LastHooks{State: fl.Dirs.State, Reads: EngineReads}.For(fl.Roster.Project)
	last, err := observe.RowHooks(ctx, rows, time.Now().Add(-hookDays), []string{session})
	if err != nil {
		return ui.Done(fmt.Sprintf("%s; whether a dialog holds it up could not be read: %v", took, err))
	}
	if h := last[session]; h != nil {
		if d, ok := contract.HookSays(h, spec.Unread); ok && d.Note == contract.AccountNote {
			return ui.NeedsYou(fmt.Sprintf("%s, and %s does not read it until a person answers the account dialog in its session; %s", notePosted, name, d.Note), "")
		}
	}
	return ui.Done(took)
}

// waitsIn opens the ending of a send whose note waits in name's inbox.
func waitsIn(name string) string { return notePosted + " and waits in " + name + "'s inbox" }

// waitsOn is why a note to name, which does not run, waits, and whether a
// person's start is what ends the wait, no round's.
func (fl *crew) waitsOn(ctx context.Context, name string) (why string, person bool) {
	const wakes = ", and a round of the fleet wakes it with the note"
	holds, err := holdsOf(fl.Dirs, fl.Roster.Project).ReadStoppedIn(ctx)
	h, held := holds[name]
	switch {
	case err != nil:
		return fmt.Sprintf("%s does not run, and why could not be read: %v", name, err), false
	case held && !plan.Wakes(h.Reason):
		return fmt.Sprintf("%s is not woken: %s", name, plan.HeldBy(h)), true
	case held:
		return name + " is " + lifecycle.DownWord(h.Reason == plan.Parked) + wakes, false
	}
	reason, queued, unread := fl.queuedFor(ctx, name)
	switch {
	case queued:
		return name + " is " + cmp.Or(observe.QueuedWhy(reason), "queued"), false
	case unread != "":
		return fmt.Sprintf("%s does not run, and whether its start is queued could not be read: %s", name, unread), false
	}
	return name + " does not run" + wakes, false
}

// queuedFor is why name's start is queued, as status reads it: the ledger
// says a hold for the fleet's own limits, and the Engine's held starts one for
// the machine's.
func (fl *crew) queuedFor(ctx context.Context, name string) (reason string, queued bool, unread string) {
	holding, err := observe.Holds(fl.Dirs, fl.Roster.Project)
	if err == nil {
		if reason, queued = holding(name); queued {
			return reason, true, ""
		}
	}
	held := statusread.ReadHeld(ctx, true, EngineHostQueue, fl.Dirs.State, fl.Roster.Project)
	if reason, queued = held.Reasons[name]; queued {
		return reason, true, ""
	}
	if err != nil {
		return "", false, err.Error()
	}
	return "", false, held.Unread
}
