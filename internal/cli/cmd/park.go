package cmd

// park, one agent put away in seconds: an agent idle at its prompt
// is closed through its launcher with no stand-down, so no NOW line, no
// commit and no push, and so none of the repo's gates. Its worktree is left
// exactly as it is, and its conversation is kept: the next start, or a note
// sent to it, resumes it. A stop needs a stand-down, and a park is not one:
// nothing is lost, because nothing it holds is touched (operator,
// 2026-10-22). A session mid turn, mid tool call or waiting on a person is
// refused, and so is one whose state could not be read.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// parkedAction is what the record calls a park.
const parkedAction = ledger.Parked

// ListUnread is a park's refusal while the runtime's list is not read.
func (standing) ListUnread(agent, why string) string {
	return fmt.Sprintf("%s is left running: claude's session list is unread, so whether it is at its prompt is not known: %s", agent, why)
}

// Park closes o.Name at its prompt, and holds it parked.
func Park(ctx context.Context, o ParkOptions) int {
	fl, code := startFleet(o.File)
	if fl == nil {
		return code
	}
	if code := declared(fl, o.Name); code != 0 {
		return code
	}
	if code := mayAct(fl, names.Park, o.Name); code != 0 {
		return code
	}
	ctx, cancel := context.WithTimeout(ctx, parkWithin)
	defer cancel()
	if !con.DryRun() {
		// The hold and the close land between two of the worker's rounds,
		// never inside one: a round that read the hold missing and the
		// session gone would start it again.
		release, ok := turnWithin(ctx, fl.Roster.Project, parkLock())
		if !ok {
			return ending.As(ending.Busy, ui.End(ui.Refused(o.Name+" is not parked, and is left as it was: a round of "+fl.Roster.Project+" held the fleet's turn past "+parkLock().String())))
		}
		defer release()
	}
	if fl.read(ctx); ctx.Err() != nil {
		return ending.As(ending.Refused, ui.End(ui.Refused(o.Name+" is not parked, and is left as it was: reading what runs took past "+parkWithin.String())))
	}
	if fl.World.Unread != "" {
		return ending.As(ending.Failed, ui.Die("what runs could not be read: %s", fl.World.Unread))
	}
	a := plan.Named(fl.Agents, o.Name)
	if why := fl.Unparkable(a); why != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	if code := fl.talkRefuses(ledger.WithYouPark, a.Name); code != 0 {
		return code
	}
	o.says("park %s  idle at its prompt: closes it with no stand-down; its worktree and its conversation are kept", a.Name)
	if code, ended := parkHanded(ctx, fl, a.Name, o.Quiet); ended {
		return code
	}
	if refused, err := parkClose(ctx, fl, a); err != nil {
		if unheld, ok := errors.AsType[notHeld](err); ok {
			return ending.As(ending.Failed, ui.Die("%v", unheld))
		}
		return ui.Die("%v", err)
	} else if refused != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused(refused)))
	}
	path, _ := stoppedFile(fl.Dirs, fl.Roster.Project) //nolint:errcheck // parkClose read it a moment ago
	why := "parked at its prompt by " + caller() + ": no stand-down; its worktree and its conversation are kept"
	if age, unread := fl.UnreadFor(a); a.Asleep && unread {
		why = fmt.Sprintf("parked at its prompt by %s: its stand-down went unread for %s, so it was cleared; its worktree and its conversation are kept", caller(), age.Round(time.Minute))
		_ = standdown.Clear(fl.Dirs, fl.Roster.Project, a.Name) //nolint:errcheck // the park holds it down either way
		con.Info("%s", why)
	}
	logStop(fl, a.Name, parkedAction, why)          //nolint:contextcheck // the record is written whatever the context says
	stop, stopped := plan.PersonsStop(path, a.Name) // the park closed it, and a stop's hold stands
	return o.ends(ui.Done(plan.ParkedSaid(a.Name, plan.NextStart(fl.World, a), stop, stopped)))
}

// goneWithin is how long a park waits for the closed session's process to
// end, and every how often it looks (each look runs ps on a Mac, and every
// 50 ms kept a core busy); parkWithin, how long its lock and its reads may
// take before it gives up, leaving the agent as it was.
var goneWithin, goneEvery, parkWithin = 5 * time.Second, 250 * time.Millisecond, 20 * time.Second //nolint:gochecknoglobals // test seam: park_test and fleet_test swap them, as launcherFor is swapped

// waitGone returns once agent's process is gone, or goneWithin passes: a send
// as claude exits after the close read it with no record, held the note.
func waitGone(r StatusReport, agent string) {
	for _, a := range r.Agents {
		for end := time.Now().Add(goneWithin); a.Name == agent && a.PID > 0 && time.Now().Before(end); time.Sleep(goneEvery) {
			if _, err := proc.StartOf(a.PID); errors.Is(err, proc.ErrGone) {
				return
			}
		}
	}
}

// parkClose holds a parked and closes it at its prompt, in the fleet's turn,
// which the caller holds: what refuses it, said, or why it failed; neither
// once it is closed.
func parkClose(ctx context.Context, fl *crew, a plan.Agent) (string, error) {
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	if err == nil {
		err = plan.HoldParked(path, a.Name, caller(), "", fl.Now()) //nolint:contextcheck // the holds file takes its own lock, bounded by plan.holdsWithin
	}
	if err != nil {
		return "", notHeld{fmt.Errorf("could not hold %s parked, so nothing was closed: %w", a.Name, err)}
	}
	// Read again just before the close: a note may have given it a turn
	// since the first read.
	fl.read(ctx)
	if why := fl.Unparkable(a); why != "" || ctx.Err() != nil {
		_ = plan.LetGo(path, a.Name) //nolint:errcheck,contextcheck // the holds file takes its own lock; it runs on; a hold left keeps it down only once it ends
		if why == "" {
			why = a.Name + " is not parked, and is left as it was: reading what runs took past " + parkWithin.String()
		}
		return why, nil
	}
	if err := fl.Launcher.Close(context.WithoutCancel(ctx), fl.World.Observed[a.Name].Handle, time.Second); err != nil {
		_ = plan.LetGo(path, a.Name) //nolint:errcheck,contextcheck // the holds file takes its own lock; the close's failure is what is said
		return "", fmt.Errorf("could not close %s: %w", a.Name, err)
	}
	waitGone(fl.report, a.Name)
	return "", nil
}

// notHeld is a park whose hold could not be written, so nothing was closed.
type notHeld struct{ error }

func (e notHeld) Unwrap() error { return e.error }
