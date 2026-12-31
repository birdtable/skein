package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/lifecycle/hooknotice"
	"github.com/birdtable/skein/internal/app/standdowns"
	"github.com/birdtable/skein/internal/app/warm"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// runtime is the fleet's runtime, as Apply's deps carry it: what a caller
// that wants only the runtime asks, so it reads no ledger.
func (fl *crew) runtime() spec.Runtime {
	return spec.Wired.Runtime("").Maker.Make(proc.Alive, fl.Homes, GitRead)
}

// deps are Apply's, for this fleet.
func (fl *crew) deps(ctx context.Context, prompts map[string]string) plan.Deps {
	last := map[string]string{}
	if x, ok := fl.folds(); ok {
		last = x.LastQueued()
	} else if lines, _, err := fl.readLedger(); err == nil {
		last = ledger.LastQueued(lines)
	}
	return plan.Deps{Launcher: fl.Launcher, Runtime: fl.runtime(), NoTrust: !fl.Roster.Trusts(), ApproveMoves: fl.approvesMoves(),
		Provide: fl.Provide, Running: fl.launchCheck, Seats: fl.seats(), Room: fl.roomTurn(), Pause: pause, Link: fl.remoteLink,
		Clone: fl.CloneRepo, Include: fl.Include, Arm: lifecycle.ArmWired, Setup: lifecycle.SetupBeside(fl.Launcher, skeinPath(), warm.Marker(fl.Dirs, fleetNow)),
		Spec: func(ctx context.Context, a plan.Agent) (spec.StartSpec, error) {
			return fl.Spec(ctx, a, prompts[a.Name])
		},
		Record: lifecycle.NewRecorder(spec.Wired).WithRoster(GitRead, fl.Roster.Path()).Record, Dirs: fl.Dirs,
		Launched: func(ctx context.Context, a plan.Agent, s string) error {
			err := writeLaunched(ctx, fl.Dirs, fl.Roster.Project, a.Name, s)
			if mark, ok := fl.Taken[a.Name]; ok {
				delete(fl.Taken, a.Name)
				if terr := inbox.TakeTo(ctx, fl.Dirs, fl.Roster.Project, a.Name, mark); terr != nil {
					err = errors.Join(err, fmt.Errorf("its inbox: marking the notes it started with taken: %w", terr))
				}
			}
			return err
		},
		Log: teeLine(ctx, plan.LedgerLog(fl.Dirs)), Lost: fl.lostLine, NewID: newID, Now: fleetNow, By: fl.By, LastQueued: last,
		Queue: loop.Queued(fl.Dirs, engineEvents(fl.Dirs.State), fl.Roster.Project, fleetNow),
		Sleep: fl.Sleep, Tell: plan.InboxTell(fl.Dirs, fl.Roster.Project, fleetNow),
		Park: fl.Park, Hooks: hooknotice.Starter(fl.Dirs),
		Woke: func(ctx context.Context, a plan.Agent) error {
			return holdsOf(fl.Dirs, fl.Roster.Project).LetGo(ctx, a.Name)
		},
		Claim: func(ctx context.Context, agent string) (func(), bool) {
			return loop.Claim(ctx, fl.Roster.Project, agent)
		},
		Outside: fl.outside()}
}

// lostLine warns of l, a line of what was done that the ledger did not take:
// the round's output is then the one place that says it.
func (fl *crew) lostLine(l spec.LedgerLine, err error) {
	fl.warn("the history did not take %q of %s (%s): %v", l.Action, l.Agent, l.Reason, err)
}

// outside is Apply's step out of the fleet's turn fl's command holds, nil
// for a round's, which holds its turn through its starts.
func (fl *crew) outside() func(context.Context, func(context.Context)) {
	if fl.turn == nil {
		return nil
	}
	return fl.turn.outside
}

// Asked reads the stand-down written for agent (loop.Requests).
func (m standing) Asked(agent string) (loop.Request, error) {
	r, err := standdowns.Read(m.fl.Dirs, m.fl.Roster.Project, agent)
	return asLoop(r), err
}

// pause waits d, or until ctx ends: plan.Deps.Pause.
func pause(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
