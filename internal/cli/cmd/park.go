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
	"strings"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// ParkOptions are park's argument.
type ParkOptions struct {
	File, Name string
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
	ctx, cancel := context.WithTimeout(ctx, parkWithin) // a busy watch holds the lock for minutes
	defer cancel()
	if !con.DryRun() {
		// The hold and the close land between two of a watch's rounds, never
		// inside one: a round that read the hold missing and the session gone
		// would start it again.
		l, by, ok := roundLock(ctx, fl.Dirs, fl.Roster.Project, parkLock())
		if !ok {
			return ending.As(ending.Busy, ui.End(ui.Refused(o.Name+" is not parked, and is left as it was: "+by.Words(fl.Now())+" held "+fl.Roster.Project+"'s round lock past "+parkLock().String())))
		}
		defer l.Release() //nolint:errcheck // the lock goes with the process anyway
	}
	if fl.read(ctx); ctx.Err() != nil {
		return ending.As(ending.Refused, ui.End(ui.Refused(o.Name+" is not parked, and is left as it was: reading what runs took past "+parkWithin.String())))
	}
	if fl.World.Unread != "" {
		return ending.As(ending.Failed, ui.Die("what runs could not be read: %s", fl.World.Unread))
	}
	a := plan.Named(fl.Agents, o.Name)
	if why := unparkable(fl, a); why != "" {
		return ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	if code := fl.talkRefuses(ledger.WithYouPark, a.Name); code != 0 {
		return code
	}
	con.Change("park %s  idle at its prompt: closes it with no stand-down; its worktree and its conversation are kept", a.Name)
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing closed", applyLine(names.Expand(names.Tool+" {park} "+a.Name+" --apply"))))
	}
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	if err == nil {
		err = plan.HoldParked(path, a.Name, caller(), "", fl.Now())
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not hold %s parked, so nothing was closed: %v", a.Name, err))
	}
	// Read again just before the close: a note may have given it a turn
	// since the first read.
	fl.read(ctx)
	if why := unparkable(fl, a); why != "" || ctx.Err() != nil {
		_ = plan.LetGo(path, a.Name) //nolint:errcheck // it runs on; a hold left keeps it down only once it ends
		if why == "" {
			why = a.Name + " is not parked, and is left as it was: reading what runs took past " + parkWithin.String()
		}
		return ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	if err := fl.Launcher.Close(context.WithoutCancel(ctx), fl.World.Observed[a.Name].Handle, time.Second); err != nil {
		_ = plan.LetGo(path, a.Name) //nolint:errcheck // the close's failure is what is said
		return ui.Die("could not close %s: %v", a.Name, err)
	}
	waitGone(fl.report, a.Name)
	why := "parked at its prompt by " + caller() + ": no stand-down; its worktree and its conversation are kept"
	if age, unread := fl.unreadFor(a); a.Asleep && unread {
		why = fmt.Sprintf("parked at its prompt by %s: its stand-down went unread for %s, so it was cleared; its worktree and its conversation are kept", caller(), age.Round(time.Minute))
		_ = standdown.Clear(fl.Dirs, fl.Roster.Project, a.Name) //nolint:errcheck // the park holds it down either way
		con.Info("%s", why)
	}
	logStop(fl, a.Name, ledger.Parked, why)
	stop, stopped := plan.PersonsStop(path, a.Name) // the park closed it, and a stop's hold stands
	return ui.End(ui.Done(plan.ParkedSaid(a.Name, plan.NextStart(fl.World, a), stop, stopped)))
}

// unparkable is why a can't be parked now, "" when it can: only a session
// skein's launcher holds, idle at its prompt, read from Claude's own list.
func unparkable(fl *crew, a plan.Agent) string {
	o := fl.World.Observed[a.Name]
	_, unread := fl.unreadFor(a)
	switch {
	case fl.World.NoList != "":
		return fmt.Sprintf("%s is left running: claude's session list is unread, so whether it is at its prompt is not known: %s", a.Name, fl.World.NoList)
	case o.Dead:
		return fmt.Sprintf("%s's process has exited: there is nothing to park. %s closes its pane", a.Name, names.Expand(names.Tool+" {stop} "+a.Name+" --apply"))
	case !o.Held && o.State.Running():
		return outsideWhy(fl, a.Name)
	case !o.Held:
		return a.Name + " is not running"
	case a.Asleep && !unread:
		return a.Name + " is left running: it was asked to stand down, and a park would cut that short"
	case o.State == contract.Idle:
		return ""
	case o.State == "" || o.State == contract.Unknown:
		return fmt.Sprintf("%s is left running: its state is unknown, so whether it is at its prompt is not known: %s", a.Name, o.Why)
	}
	return fmt.Sprintf("%s is left running: it is %s, not idle at its prompt. A park never closes a session mid turn", a.Name, o.State)
}

// unreadFor is how long a's stand-down has waited, and whether that is past
// the roster's standdown_unread_after: an agent idle at its prompt takes no
// turn, so its hook never reads it. One with no time is never old.
func (fl *crew) unreadFor(a plan.Agent) (time.Duration, bool) {
	limit, ok := fl.Roster.StandDownUnreadLimit()
	if !ok || a.AsleepAt.IsZero() || fl.World.Observed[a.Name].State != contract.Idle {
		return 0, false
	}
	age := fl.Now().Sub(a.AsleepAt)
	return age, age >= limit
}

// park is the watch's park of a, for the start act names: the hold,
// then the close, in the round that planned it. A failed close lets the hold
// go, and it runs on.
func (fl *crew) park(ctx context.Context, a plan.Agent, act plan.Action, o plan.Observed) (string, error) {
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	if err == nil {
		err = plan.HoldParked(path, a.Name, caller(), "made room: "+strings.TrimSuffix(act.Reason, ": parks it to make room"), fl.Now())
	}
	if err != nil {
		return "", fmt.Errorf("holding it parked: %w", err)
	}
	if err := fl.Launcher.Close(ctx, o.Handle, time.Second); err != nil {
		_ = plan.LetGo(path, a.Name) //nolint:errcheck // the close's failure is what is said
		return "", fmt.Errorf("closing it: %w", err)
	}
	waitGone(fl.report, a.Name)
	logStop(fl, a.Name, ledger.Parked, "parked: "+act.Reason)
	return "parked to make room", nil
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
