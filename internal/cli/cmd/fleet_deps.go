package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/app/lifecycle/hooknotice"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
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
	return plan.Deps{Launcher: fl.Launcher, Runtime: spec.Wired.Runtime("").Maker.Make(proc.Alive, fl.Homes, GitRead),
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
		Log: tee(plan.LedgerLog(fl.Dirs)), NewID: newID, Now: fleetNow, By: caller(), LastQueued: last,
		Queue: loop.Queued(fl.Dirs, engineEvents(fl.Dirs.State), fl.Roster.Project, fleetNow),
		Sleep: fl.Sleep, Tell: plan.InboxTell(fl.Dirs, fl.Roster.Project, fleetNow),
		Park: fl.Park, Hooks: tellHooks(fl.Dirs),
		Woke: func(a plan.Agent) error {
			path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
			if err == nil {
				err = plan.LetGo(path, a.Name)
			}
			return err
		}}
}

// Asked reads the stand-down written for agent (loop.Requests).
func (m standing) Asked(agent string) (loop.Request, error) {
	r, err := standdown.Read(m.fl.Dirs, m.fl.Roster.Project, agent)
	return asLoop(r), err
}

// tellHooks is plan.Deps' Hooks: hooknotice's Start for each launched start,
// under the state folder of d.
func tellHooks(d paths.Dirs) func(ctx context.Context, s plan.HookStart) error {
	return func(ctx context.Context, s plan.HookStart) error {
		_, err := hooknotice.Start(ctx, d, hooknotice.Starting{Project: s.Project, Agent: s.Agent, Repo: s.Dir, Lead: s.Lead, Dir: s.Dir, Path: s.Path, Now: s.Now})
		return err
	}
}
