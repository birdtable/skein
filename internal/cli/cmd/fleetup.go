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
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// Up is the plan, and does it, or under --dry-run says it, and has the Engine own
// the fleet, whose worker makes every round after this one.
func Up(_ paths.Dirs, o PlanOptions) int { return upIn(rootCtx(), o) }

// upIn is Up for the caller, and in the environment, ctx carries.
func upIn(ctx context.Context, o PlanOptions) int {
	if code := personsFlags(ctx, o.PastLimit, o.Account); code != 0 {
		return code
	}
	end := runcost.Trace("step fleet open")
	fl, code := upsFleet(ctx, o)
	end()
	if fl == nil {
		return code
	}
	ctx, stop := proc.StopContext(ctx)
	defer stop()
	if code := startHeld(ctx, fl); code != 0 {
		return code
	}
	fl.PastLimit, fl.Account = o.PastLimit, o.Account
	fl.Releases, fl.Handed = true, commandOf(ctx) != nil
	if fl.treeNote, code = keepToTree(ctx, fl, names.VerbStart); code != 0 {
		return code
	}
	if !con.DryRun() {
		if code := liftTree(ctx, fl); code != 0 {
			return code
		}
		defer fl.round(ctx)()
	}
	code, moved := upOnce(ctx, fl, o, false)
	if moved {
		// the round of a fleet the Engine owns starts who waits, so a start
		// typed beside it plans what that round is already doing
		con.Info("%s", con.Note("the fleet moved since this plan, so nothing of it was applied; planned once more:"))
		code, _ = upOnce(ctx, fl, o, true)
	}
	return code
}

// upOnce is one plan of up's, and its apply. moved is whether the Engine's
// worker found the fleet moved from it, so nothing was applied and nothing is
// said. again is the plan after that one: read live, since the world the
// first was planned from is what the fleet moved from, and refused where the
// fleet moved once more. It lifts no stop, as the worker's plan does not
// (Handed): up lifted those there were, so one made in between holds.
func upOnce(ctx context.Context, fl *crew, o PlanOptions, again bool) (code int, moved bool) {
	planned := upPlan
	if again {
		planned, fl.Handed = planFor, true
	}
	p, code := planned(ctx, fl)
	if code != 0 {
		return code, false
	}
	if con.DryRun() {
		toldPlan(p)
	}
	end := runcost.Trace("step up moves")
	moves := fl.moves(ctx)
	end()
	printPlan(p)
	if !again {
		fl.sayAfter(ctx)
	}
	settled, code := ownsUp(ctx, fl, p.Blind())
	if code != 0 {
		return code, false
	}
	if err := pluginFor(fl, p); err != nil {
		return ui.Die("could not write skein's plugin: %v", err), false
	}
	if p.Blind() {
		// Nothing starts. Applied, the refusals go in the ledger.
		if !con.DryRun() {
			plan.Apply(ctx, p, fl.Agents, fl.World.Observed, fl.deps(ctx, nil))
		}
		return settled(blindEnd()), false
	}
	if con.DryRun() {
		return dryRan("nothing started"), false
	}
	c := spec.EngineCommand{Command: names.VerbUp, Args: upArgs(o), Caller: agentEnv()}
	code, from := handPlan(ctx, fl, c, withMoves(p, moves), func() int {
		// The idle agents' old workspaces go first, so a start makes the new one.
		for _, why := range applyMoves(ctx, fl.Launcher, fl.Roster.Project, moves) {
			con.Info("%s", con.Attn(why))
		}
		return applyPlan(ctx, fl, p, nil)
	})
	switch {
	case from != nil && !again:
		return 0, true
	case from != nil:
		code = endedAs(*from)
	}
	if untaken(code) {
		return code, false
	}
	return settled(code), false
}

// upPlan is up's plan. One the Engine's worker will apply is planned from
// the world its last round kept, as start's and send's are, so the asker
// does not read the whole fleet, its ledger among it, before handing the
// worker a plan it makes again; the worker applies only the plan it makes
// (handAs). Any other up reads the fleet itself.
func upPlan(ctx context.Context, fl *crew) (plan.Plan, int) {
	if con.DryRun() || commandOf(ctx) != nil || commandDoor(ctx, fl) == nil {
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
	res := toldApply(p, plan.Apply(ctx, p, fl.Agents, fl.World.Observed, fl.deps(ctx, prompts)))
	sleeps := map[string]bool{}
	for _, a := range p.Actions {
		sleeps[a.Agent] = a.Do == plan.Sleep || a.Do == plan.Park
	}
	started, kept := 0, 0
	var warned, fell []string
	for _, r := range res {
		switch {
		case r.Err != "" && sleeps[r.Agent]:
			kept++
			warned = append(warned, fmt.Sprintf("%s was not put down: %s", r.Agent, r.Err))
		case r.Err != "":
			fell = append(fell, r.Agent)
			warned = append(warned, fmt.Sprintf("%s did not start: %s", r.Agent, r.Err))
		case sleeps[r.Agent]:
			con.Info("%s", con.Note(r.Agent+": "+r.Did))
		default:
			started++
		}
	}
	ui.Warns(warned)
	held, blocked := p.Count(plan.Queued, plan.Wait), p.Count(plan.Blocked)
	switch {
	case len(warned) > 0:
		return closed(ctx, applyFailed(started, held, kept, fell))
	case blocked > 0:
		// a blocked start waits on what its line names, which no retry
		// changes: not ready until it is set
		return ending.As(ending.NotReady, closed(ctx, ui.Refused(fmt.Sprintf("%d started, %d blocked: each blocked line says what is missing and where it is set", started, blocked))))
	case held > 0:
		return closed(ctx, heldEnding(started, held))
	}
	return closed(ctx, ui.Done(fmt.Sprintf("started %d; the roster runs", started)))
}

// heldEnding is a run that queued starts: stopped at, with the line that
// starts them as room frees. A start held behind its lead or an account's
// limit needs no one; one a guard holds at its limit that only a person
// lifts is in Needs you (state.NeedFor), and each queued agent says what
// holds it.
func heldEnding(started, held int) ui.Ending {
	return ui.StoppedAt(startedWords(started, held), names.Expand(names.Tool+" {status}")+" shows them: each starts by itself as room frees").Because(reasons.CauseQueued)
}

// projectFile is name in project's folder of skein's state: the fleet worker's log,
// and a plist from before the Engine.
func projectFile(d paths.Dirs, project, name string) (string, error) {
	if d.State == "" {
		return "", errors.New("skein's state folder is not known")
	}
	return filepath.Join(d.State, project, name), nil
}
