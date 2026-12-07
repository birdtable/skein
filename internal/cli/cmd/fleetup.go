package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Up is the plan, and with --apply does it; with --watch it hands the fleet
// to the Engine, whose worker makes its rounds, and starts no watch itself.
func Up(d paths.Dirs, o PlanOptions) int { //nolint:gocognit // as on main; the signature only takes the run's Dirs (#3455)
	if code := personsFlags(o.PastLimit, o.Account); code != 0 {
		return code
	}
	if o.Watch && o.Foreground {
		return ending.As(ending.Usage, ui.Die("--watch --foreground: the watch runs in the Engine, a worker for each fleet, and up starts none; --apply --watch hands the fleet to the Engine, and %s runs one fleet's rounds in this terminal", workerLine("<skein.toml>")))
	}
	if flag := watchFlag(o); flag != "" && o.Watch {
		return ending.As(ending.Usage, ui.Die("%s with --watch: the Engine's worker takes no flags, so its rounds can't carry it; give it to up --apply without --watch, which makes one round", flag))
	}
	if o.Log != "" && !o.Watch {
		return ending.As(ending.Usage, ui.Die("--log is the watch's log: it goes with --watch"))
	}
	if o.WatchBinary != "" && o.WatchBinary != watchThis {
		return ending.As(ending.Usage, ui.Die("--watch-binary=%s: the one value is this, the binary that runs now", o.WatchBinary))
	}
	if o.Watch && con.DryRun() {
		return dryWatch(d, o)
	}
	if o.JSON && !con.DryRun() {
		return ending.As(ending.Usage, ui.Die("--json is the plan's form, so it is a dry run's: drop --apply, or --json"))
	}
	fl, code := upsFleet(o)
	if fl == nil {
		return code
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if o.Watch {
		return loadWatch(ctx, fl, o.WatchBinary == watchThis)
	}
	fl.PastLimit, fl.Account = o.PastLimit, o.Account
	fl.Releases = true
	if !con.DryRun() {
		defer fl.round(ctx).Release() //nolint:errcheck // the lock goes with the process anyway
		if act.Load() == nil {        // the Engine's worker lifts no hold: its caller did
			if code := releaseStopped(fl, nil); code != 0 {
				return code
			}
		}
	}
	p, code := planFor(ctx, fl)
	if code != 0 {
		return code
	}
	if con.DryRun() && o.JSON {
		if code := printJSON(p); code != 0 || !p.Blind() {
			return code
		}
		return ending.Code(ending.Failed)
	}
	moves := fl.moves(ctx)
	printPlan(p)
	if err := pluginFor(fl, p); err != nil {
		return ui.Die("could not write skein's plugin: %v", err)
	}
	if p.Blind() {
		// Nothing starts. Applied, the refusals go in runs.jsonl.
		if !con.DryRun() {
			plan.Apply(ctx, p, fl.Agents, fl.World.Observed, fl.deps(nil))
		}
		return blindEnd()
	}
	if con.DryRun() {
		return ui.End(ui.NeedsYou("dry run, nothing started", applyLine(names.Expand(names.Tool+" {up} --apply"))))
	}
	return handOrApply(ctx, fl, names.Up, upArgs(o), withMoves(p, moves), func() int {
		// The idle agents' old workspaces go first, so a start makes the new one.
		for _, why := range applyMoves(ctx, fl.Launcher, fl.Roster.Project, moves) {
			con.Info("%s", con.Attn(why))
		}
		return applyPlan(ctx, fl, p, nil)
	})
}

// withMoves is p with an action for each workspace move up would apply, so
// the digest the Engine's worker is held to covers the moves shown too.
func withMoves(p plan.Plan, moves []spec.Move) plan.Plan {
	p.Actions = slices.Clone(p.Actions)
	for _, m := range moves {
		if !m.Live {
			p.Actions = append(p.Actions, plan.Action{Agent: m.Agent, Do: "move"})
		}
	}
	return p
}

// oneRound holds the project's round lock while it plans and applies, so a
// watch's round and a person's apply take turns, a wait said.
// nil when it could not be taken, said, and the apply goes on alone.
func oneRound(ctx context.Context, d paths.Dirs, project string) *plan.WatchLock {
	return loop.Lock(ctx, d, project, con.Info, ui.Warn)
}

// eachInARound is try holding the project's round lock for each attempt,
// so run's start and a running watch's round take turns, as up's and
// start's do. A dry run starts nothing and takes none.
func eachInARound(d paths.Dirs, project string, try func(context.Context) (bool, string, error)) func(context.Context) (bool, string, error) {
	if con.DryRun() {
		return try
	}
	return func(ctx context.Context) (bool, string, error) {
		defer oneRound(ctx, d, project).Release() //nolint:errcheck // the lock goes with the process anyway
		return try(ctx)
	}
}

// registerFor puts f's project in the machine's registry, which the
// hook reads it through, so a session skein starts is briefed: a Change, so
// a dry run says it would.
func registerFor(d paths.Dirs, f *formation.Formation) error {
	abs := rosterPath(f)
	if e, ok, err := registry.Lookup(d, f.Project); err != nil {
		return err
	} else if ok && e.File == abs {
		return nil
	}
	con.Change("register %s  %s, in projects.toml", f.Project, ui.Name(abs))
	if con.DryRun() {
		return nil
	}
	_, err := registry.Register(d, f.Project, abs, time.Now())
	return err
}

// pluginFor writes skein's plugin where it is missing or stale, when p
// starts anything: in a dry run it says it would.
func pluginFor(fl *crew, p plan.Plan) error {
	if p.Count(plan.Start, plan.Resume, plan.Restart) == 0 {
		return nil
	}
	if err := ensurePlugin(fl.Dirs); err != nil {
		return err
	}
	return registerFor(fl.Dirs, fl.Roster)
}

// applyPlan does p; the plugin is written already (pluginFor).
func applyPlan(ctx context.Context, fl *crew, p plan.Plan, prompts map[string]string) int {
	res := plan.Apply(ctx, p, fl.Agents, fl.World.Observed, fl.deps(prompts)) //nolint:contextcheck // a start's wake line is written by ledger.Append, which takes no context
	sleeps := map[string]bool{}
	for _, a := range p.Actions {
		sleeps[a.Agent] = a.Do == plan.Sleep || a.Do == plan.Park
	}
	failed, started := 0, 0
	for _, r := range res {
		switch {
		case r.Err != "" && sleeps[r.Agent]:
			failed++
			ui.Warn("%s was not put down: %s", r.Agent, r.Err)
		case r.Err != "":
			failed++
			ui.Warn("%s did not start: %s", r.Agent, r.Err)
		case sleeps[r.Agent]:
			con.Info("%s", con.Note(r.Agent+": "+r.Did))
		default:
			started++
		}
	}
	held, blocked := p.Count(plan.Queued, plan.Wait), p.Count(plan.Blocked)
	switch {
	case failed > 0:
		return ui.End(ui.Failed(fmt.Sprintf("%d of %d actions failed; each is in runs.jsonl", failed, len(res))))
	case blocked > 0:
		// a blocked start waits on what its line names, which no retry
		// changes: not ready until it is set
		return ending.As(ending.NotReady, ui.End(ui.Refused(fmt.Sprintf("started %d, %d blocked: each blocked line says what is missing and where it is set", started, blocked))))
	case held > 0:
		return ui.End(heldEnding(started, held))
	}
	return ui.End(ui.Done(fmt.Sprintf("started %d; the roster runs", started)))
}

// heldEnding is a run that queued starts: stopped at, with the line that
// starts them as room frees. A queue is never "needs you": what holds a
// start is a guard's limit, which no one can lift by answering
// (state.NeedOf), and each queued agent says what holds it.
func heldEnding(started, held int) ui.Ending {
	return ui.StoppedAt(fmt.Sprintf("started %d, %d queued", started, held), names.Expand(names.Tool+" {up} --apply --watch")+" starts them as room frees")
}

// projectFile is name in project's folder of skein's state: the watch's lock
// and log, and the launchd agent's plist.
func projectFile(d paths.Dirs, project, name string) (string, error) {
	if d.State == "" {
		return "", errors.New("skein's state folder is not known")
	}
	return filepath.Join(d.State, project, name), nil
}
