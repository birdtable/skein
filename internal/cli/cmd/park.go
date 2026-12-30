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
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// parkedAction is what the record calls a park.
const parkedAction = ledger.Parked

// ListUnread is a park's refusal while the runtime's list is not read.
func (standing) ListUnread(agent, why string) string {
	return fmt.Sprintf("%s is left running: claude's session list is unread, so whether it is at its prompt is not known: %s", agent, why)
}

// Park closes o.Name at its prompt, and holds it parked, or does so for each
// of several.
func Park(ctx context.Context, o ParkOptions) int {
	if o.Team != "" || len(o.Names) > 0 {
		return parkSeveral(ctx, o)
	}
	fl, code := startFleet(ctx, o.File)
	if fl == nil {
		return code
	}
	if code := declared(fl, o.Name); code != 0 {
		return code
	}
	if code := mayAct(ctx, fl, names.VerbPark, o.Name); code != 0 {
		return code
	}
	parent, within := ctx, o.within()
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	if !con.DryRun() {
		// The hold and the close land between two of the worker's rounds,
		// never inside one: a round that read the hold missing and the
		// session gone would start it again.
		release, ok := turnWithin(ctx, fl.Roster.Project, parkLockFor(within))
		if !ok {
			return ending.As(ending.Busy, closed(ctx, ui.Refused(o.Name+" is not paused, and is left as it was: a round of "+fl.Roster.Project+" held the fleet's turn past "+parkLockFor(within).String()+retryWith(o))))
		}
		defer release()
	}
	if fl.read(ctx); ctx.Err() != nil {
		return ending.As(ending.Refused, closed(ctx, ui.Refused(o.Name+" is not paused, and is left as it was: reading what runs took past "+within.String()+retryWith(o))))
	}
	if fl.World.Unread != "" {
		return ending.As(ending.Failed, died(ctx, "what runs could not be read: %s", fl.World.Unread))
	}
	a := plan.Named(fl.Agents, o.Name)
	if why := fl.Unparkable(a); why != "" {
		return ending.As(ending.Refused, closed(ctx, ui.Refused(why).Because(parkCause(fl, a))))
	}
	if code := fl.talkRefuses(ctx, ledger.WithYouPark, a.Name); code != 0 {
		return code
	}
	o.says("pause %s  idle at its prompt: closes it with no stand-down; its worktree and its conversation are kept", a.Name)
	if code, ended := parkHanded(parent, fl, o); ended {
		if code == 0 && !con.DryRun() { // a dry run says it before its last line
			fl.letGo(parent, []string{a.Name})
		}
		return code
	}
	if refused, err := fl.ParkAtPrompt(ctx, a, callerOf(ctx), o.For, fl.read, within); err != nil {
		if unheld, ok := errors.AsType[loop.NotHeld](err); ok {
			return ending.As(ending.Failed, died(ctx, "%v", unheld))
		}
		return died(ctx, "%v", err)
	} else if refused != "" {
		return ending.As(ending.Refused, closed(ctx, ui.Refused(refused).Because(parkCause(fl, a))))
	}
	code = parkedAt(ctx, fl, a, o)
	if code == 0 {
		fl.letGo(parent, []string{a.Name})
	}
	return code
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
