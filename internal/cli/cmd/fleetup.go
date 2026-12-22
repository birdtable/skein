package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Up is the plan, and with --apply does it; with --watch it hands the fleet
// to the Engine, whose worker makes its rounds, and starts no watch itself.
func Up(d paths.Dirs, o PlanOptions) int { return upIn(rootCtx(), d, o) }

// upIn is Up for the caller, and in the environment, ctx carries.
func upIn(ctx context.Context, d paths.Dirs, o PlanOptions) int { //nolint:gocognit // as on main; the signature only takes the run's context and Dirs
	if code := personsFlags(ctx, o.PastLimit, o.Account); code != 0 {
		return code
	}
	if flag := watchFlag(o); flag != "" && o.Watch {
		return ending.As(ending.Usage, ui.Die("%s with --watch: the Engine's worker takes no flags, so its rounds can't carry it; give it to up --apply without --watch, which makes one round", flag))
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
	end := runcost.Trace("step fleet open")
	fl, code := upsFleet(ctx, o)
	end()
	if fl == nil {
		return code
	}
	ctx, stop := proc.StopContext(ctx)
	defer stop()
	if o.Watch {
		return loadWatch(ctx, fl, o.WatchBinary == watchThis)
	}
	fl.PastLimit, fl.Account = o.PastLimit, o.Account
	fl.Releases, fl.Handed = true, commandOf(ctx) != nil
	if !con.DryRun() {
		if code := liftHolds(ctx, fl, nil); code != 0 {
			return code
		}
		defer fl.round(ctx)()
	}
	p, code := upPlan(ctx, fl)
	if code != 0 {
		return code
	}
	if con.DryRun() && o.JSON {
		if code := printJSON(p); code != 0 || !p.Blind() {
			return code
		}
		return ending.Code(ending.Failed)
	}
	end = runcost.Trace("step up moves")
	moves := fl.moves(ctx)
	end()
	printPlan(p)
	if err := pluginFor(fl, p); err != nil {
		return ui.Die("could not write skein's plugin: %v", err)
	}
	if p.Blind() {
		// Nothing starts. Applied, the refusals go in the ledger.
		if !con.DryRun() {
			plan.Apply(ctx, p, fl.Agents, fl.World.Observed, fl.deps(ctx, nil)) //nolint:contextcheck // the launch rows bound their own wait (launchWait)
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

// upPlan is up's plan. One the Engine's worker will apply is planned from
// the world its last round kept, as start's and send's are, so the asker
// does not read the whole fleet, its ledger among it, before handing the
// worker a plan it makes again; the worker applies only the plan it makes
// (handAs). Any other up reads the fleet itself.
func upPlan(ctx context.Context, fl *crew) (plan.Plan, int) {
	if con.DryRun() || commandOf(ctx) != nil || commandDoor(fl) == nil {
		return planFor(ctx, fl)
	}
	fl.aheadPhase(ctx)
	fl.readKept(ctx)
	return planRead(ctx, fl)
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

// eachInARound is try holding the fleet's turn for each attempt, so run's
// start and the worker's round take turns, as up's and start's do. A dry
// run starts nothing and takes none.
func eachInARound(project string, try func(context.Context) (bool, string, error)) func(context.Context) (bool, string, error) {
	if con.DryRun() {
		return try
	}
	return func(ctx context.Context) (bool, string, error) {
		defer fleetTurn(ctx, project)()
		return try(ctx)
	}
}

// registerFor puts f's project in the machine's registry, which the
// hook reads it through, so a session skein starts is briefed: a Change, so
// a dry run says it would.
func registerFor(d paths.Dirs, f *formation.Formation) error {
	abs := rosterPath(f)
	if e, ok, err := registry.Lookup(d, f.Project); err != nil && con.DryRun() {
		return err // a write reads the rows after it starts the Engine (registry.Up)
	} else if err == nil && ok && e.File == abs {
		return nil
	}
	con.Change("register %s  %s, in the machine's database", f.Project, ui.Name(abs))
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
	res := plan.Apply(ctx, p, fl.Agents, fl.World.Observed, fl.deps(ctx, prompts)) //nolint:contextcheck // a start's wake line is written by ledger.Append, which takes no context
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
		return closed(ctx, ui.Failed(fmt.Sprintf("%d of %d actions failed; each is in the ledger", failed, len(res))))
	case blocked > 0:
		// a blocked start waits on what its line names, which no retry
		// changes: not ready until it is set
		return ending.As(ending.NotReady, closed(ctx, ui.Refused(fmt.Sprintf("started %d, %d blocked: each blocked line says what is missing and where it is set", started, blocked))))
	case held > 0:
		return closed(ctx, heldEnding(started, held))
	}
	return closed(ctx, ui.Done(fmt.Sprintf("started %d; the roster runs", started)))
}

// heldEnding is a run that queued starts: stopped at, with the line that
// starts them as room frees. A queue is never "needs you": what holds a
// start is a guard's limit, which no one can lift by answering
// (state.NeedOf), and each queued agent says what holds it.
func heldEnding(started, held int) ui.Ending {
	return ui.StoppedAt(fmt.Sprintf("started %d, %d queued", started, held), names.Expand(names.Tool+" {up} --apply --watch")+" starts them as room frees")
}

// projectFile is name in project's folder of skein's state: the fleet worker's log,
// and a plist from before the Engine.
func projectFile(d paths.Dirs, project, name string) (string, error) {
	if d.State == "" {
		return "", errors.New("skein's state folder is not known")
	}
	return filepath.Join(d.State, project, name), nil
}
