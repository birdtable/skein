package cmd

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/watch"
)

// RunOptions are run's arguments and flags.
type RunOptions struct {
	File, Kind, Task, Branch string
	// Wait is how long to wait for room, 0 for not at all.
	Wait time.Duration
	// PastLimit lifts the account limit's hold on this start.
	PastLimit bool
	// Account puts the instance on an account, a label or auto, in place of
	// its kind's pin.
	Account string
}

func hex4() string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Run starts a throwaway instance of a kind, queued up to --wait, until
// ctx ends: the command tree's, which a signal ends, or the worker's.
func Run(ctx context.Context, o RunOptions) int {
	if code := personsFlags(o.PastLimit, o.Account); code != 0 {
		return code
	}
	return run(ctx, o)
}

func run(ctx context.Context, o RunOptions) int { //nolint:gocognit // the context is the caller's now; the body is as complex as it was, and a split would grow the surface past its budget
	if o.Branch != "" {
		return ending.As(ending.Failed, ui.Die("--branch waits for skein to make worktrees (G-087)"))
	}
	fl, code := openFleetOn(o.File, o.Account)
	if fl != nil {
		fl, code = woken(ctx, fl) // the plan reads the ledger, which the Engine keeps
	}
	if fl == nil {
		return code
	}
	if !slices.Contains(fl.Tree.Kinds(), o.Kind) || slices.Contains(fl.Tree.Agents(), o.Kind) {
		return ending.As(ending.Usage, ui.Die("%s declares no kind called %s", fl.Roster.Project, o.Kind))
	}
	e, err := fl.Tree.Resolve(o.Kind)
	if err != nil {
		return ending.As(ending.Usage, ui.Die("%s", err.Error()))
	}
	name := runName(o.Kind)
	parent := caller()
	in := instance{Kind: o.Kind, Parent: parent, Task: o.Task, At: time.Now().UTC()}
	if a, ok := fl.Roster.Agent(parent); ok {
		in.Team = a.Team
	} else {
		in.Parent = ""
	}
	why := o.Task
	if why == "" {
		why = "no task given; its start prompt"
	}
	inst := plan.Agent{Name: name, Kind: o.Kind, Team: in.Team, Parent: in.Parent, Index: len(fl.Roster.Agents), Effective: e, Instance: true, Run: true, Why: why, PastLimit: o.PastLimit}.OnAccount(o.Account)
	try := func(ctx context.Context) (bool, string, error) {
		fl.read(ctx)
		only(fl, name)
		fl.Agents = append(fl.Agents, inst)
		fl.World.Agents = fl.Agents
		p := plan.Make(ctx, fl.World, fl.guards(), fl.Now())
		if p.Unread != "" {
			return false, p.Unread, fmt.Errorf("%s", p.Unread)
		}
		place(ctx, fl, &p)
		a, _ := actionFor(p, name)
		if heldBack(a) {
			return false, a.Reason, fmt.Errorf("%s", a.Reason)
		}
		if !a.Starts() {
			return false, a.Reason, nil
		}
		one := plan.Plan{Project: p.Project, Actions: []plan.Action{a}}
		one.Warnings = fl.homeWrites(ctx, one)
		printPlan(one)
		if con.DryRun() {
			return true, "dry run", nil
		}
		if done, reason, handed, err := handRun(ctx, fl, o, name, one); handed || err != nil {
			return done, reason, err
		}
		if err := registerFor(fl.Dirs, fl.Roster); err != nil {
			return false, "", err
		}
		if err := writeInstance(fl.Dirs, fl.Roster.Project, name, in); err != nil {
			return false, "", err
		}
		res := plan.Apply(ctx, plan.Plan{Project: p.Project, Actions: []plan.Action{a}}, fl.Agents, fl.World.Observed, fl.deps(map[string]string{name: o.Task})) //nolint:contextcheck // a start's wake line is written by ledger.Append, which takes no context
		if len(res) == 1 && res[0].Err != "" {
			return false, "", fmt.Errorf("%s", res[0].Err)
		}
		return true, "started", nil
	}
	try = eachInARound(fl.Roster.Project, try)
	if con.DryRun() {
		done, reason, err := try(ctx)
		switch {
		case err != nil:
			return ending.As(ending.Failed, ui.Die("%v", err))
		case done:
			return ui.End(ui.NeedsYou("dry run, nothing started", applyLine(names.Expand(names.Tool+" {run} "+o.Kind+" … --apply"))))
		}
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s would be held: %s", name, reason))))
	}
	start := time.Now()
	if o.Wait > 0 {
		fl.by = fleetNow().Add(o.Wait) // each try's hand-off ends with the wait, not ready where the Engine said nothing
	}
	reason, expired, err := plan.WaitFor(ctx, time.Now, start.Add(o.Wait), plan.Floor,
		[]plan.Trigger{plan.RunsChanged(statusPoll, plan.LedgerOf(fl.Dirs, fl.Roster.Project))}, try)
	switch {
	case err != nil:
		return notStarted(name, err)
	case expired && o.Wait > 0:
		line := fmt.Sprintf("waited %s, %s", o.Wait, reason)
		_ = toldOrWritten(ledger.Append)(fl.Dirs, ledger.Line{Project: fl.Roster.Project, Agent: name, Action: ledger.Expired, Reason: line, By: caller()}) //nolint:errcheck // the exit says it
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s expired: %s", name, line))))
	case expired:
		_ = toldOrWritten(ledger.Append)(fl.Dirs, ledger.Line{Project: fl.Roster.Project, Agent: name, Action: ledger.Refused, Reason: reason, By: caller()}) //nolint:errcheck // the exit says it
		return ending.As(ending.Refused, ui.End(ui.Refused(fmt.Sprintf("%s refused: %s. --wait 30m queues it", name, reason))))
	}
	return ui.End(ui.Done(fmt.Sprintf("started %s, reporting to %s", name, parentOr(in.Parent))))
}

func parentOr(p string) string {
	if p == "" {
		return "the operator"
	}
	return p
}

func writeInstance(d paths.Dirs, project, name string, in instance) error {
	p, err := instancePath(d, project, name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(in)
	return write.File(p, append(b, '\n'), write.Mode(0o600))
}

// outsideHolds are the agents p refuses a start for over a process skein did
// not start, as findings: their notes cannot be delivered, and the lead and
// the operator are told so once.
func outsideHolds(p plan.Plan, agents []plan.Agent) []watch.Finding {
	parent := map[string]string{}
	for _, a := range agents {
		parent[a.Name] = a.Parent
	}
	var out []watch.Finding
	for _, a := range p.Actions {
		if a.Do == plan.Queued && a.Guard == guard.NameHolder {
			out = append(out, watch.OutsideFinding(a.Agent, parent[a.Agent], a.Reason))
		}
	}
	return out
}
