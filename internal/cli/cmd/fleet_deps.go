package cmd

import (
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/lifecycle/hooknotice"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
)

// deps are Apply's, for this fleet.
func (fl *crew) deps(prompts map[string]string) plan.Deps {
	last := map[string]string{}
	if lines, _, err := ledger.Read(fl.Dirs, fl.Roster.Project); err == nil {
		for _, l := range lines {
			switch l.Action {
			case ledger.Queued:
				last[l.Agent] = l.Reason
			case ledger.Started, ledger.Resumed:
				delete(last, l.Agent)
			}
		}
	}
	return plan.Deps{Launcher: fl.Launcher, Runtime: spec.Wired.Runtime("").Maker.Make(proc.Alive, fl.Homes, GitRead), NoTrust: !fl.Roster.Trusts(),
		Provide: fl.Provide, Running: fl.launchCheck,
		Clone: fl.CloneRepo, Include: fl.Include, Arm: armClone,
		Spec:   func(a plan.Agent) (spec.StartSpec, error) { return fl.Spec(a, prompts[a.Name]) },
		Record: lifecycle.NewRecorder(spec.Wired).WithRoster(GitRead, fl.Roster.Path()).Record, Dirs: fl.Dirs,
		Launched: func(a plan.Agent, s string) error {
			err := writeLaunched(fl.Dirs, fl.Roster.Project, a.Name, s)
			if mark, ok := fl.Taken[a.Name]; ok {
				delete(fl.Taken, a.Name)
				if terr := inbox.TakeTo(fl.Dirs, fl.Roster.Project, a.Name, mark); terr != nil {
					err = errors.Join(err, fmt.Errorf("its inbox: marking the notes it started with taken: %w", terr))
				}
			}
			return err
		},
		Log: fl.runLog(), NewID: newID, Now: fleetNow, By: fl.By, LastQueued: last,
		Queue: loop.Queued(fl.Dirs, engineEvents(fl.Dirs.State), fl.Roster.Project, fleetNow),
		Sleep: fl.Sleep, Tell: plan.InboxTell(fl.Dirs, fl.Roster.Project, fleetNow),
		Park: fl.Park, Hooks: hooknotice.Starter(fl.Dirs),
		Woke: func(a plan.Agent) error {
			return holdsOf(fl.Dirs, fl.Roster.Project).LetGo(a.Name)
		}}
}

// Asked reads the stand-down written for agent (loop.Requests).
func (m standing) Asked(agent string) (loop.Request, error) {
	r, err := standdown.Read(m.fl.Dirs, m.fl.Roster.Project, agent)
	return asLoop(r), err
}

// runLog is the run log's writer for fl's applies: a Command's lines are
// kept as what it did too (tee), and a round's are only written, so a round
// that runs while a Command waits for the fleet's turn is never told as the
// Command's doing.
func (fl *crew) runLog() func(spec.LedgerLine) error {
	if fl.Watching {
		return plan.LedgerLog(fl.Dirs)
	}
	return tee(plan.LedgerLog(fl.Dirs))
}
