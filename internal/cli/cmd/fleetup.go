package cmd

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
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
	code, moved, meant := upOnce(ctx, fl, o, false)
	if moved {
		o.meant = meant
		// the round of a fleet the Engine owns starts who waits, so a start
		// typed beside it plans what that round is already doing
		con.Info("%s", con.Note("the fleet moved since this plan, so nothing of it was applied; planned once more:"))
		code, _, _ = upOnce(ctx, fl, o, true)
	}
	return code
}

// upOnce is one plan of up's, and its apply. moved is whether the Engine's
// worker found the fleet moved from it, so nothing was applied and nothing is
// said, and meant is who it would have started. again is the plan after that one: read live, since the world the
// first was planned from is what the fleet moved from, and refused where the
// fleet moved once more. It lifts no stop, as the worker's plan does not
// (Handed): up lifted those there were, so one made in between holds.
func upOnce(ctx context.Context, fl *crew, o PlanOptions, again bool) (code int, moved bool, meant []string) {
	fl.meant = o.meant
	planned := upPlan
	if again {
		planned, fl.Handed = planFor, true
	}
	p, code := planned(ctx, fl)
	if code != 0 {
		return code, false, nil
	}
	if con.DryRun() {
		toldPlan(p)
	}
	end := runcost.Trace("step up moves")
	moves := fl.moves(ctx)
	end()
	if startsAloud(ctx, fl, p) {
		fl.starting = startingLines(fl, p)
	} else {
		printPlan(p)
		if !again {
			fl.sayAfter(ctx)
		}
	}
	// before the Engine owns the fleet, so a name another fleet has is refused first
	if err := readyFor(ctx, fl, p); err != nil {
		return ui.Die("%v", err), false, nil
	}
	settled, code := ownsUp(ctx, fl, p.Blind())
	if code != 0 {
		return code, false, nil
	}
	if fl.starting != nil {
		fl.starting.engine(ctx)
	}
	if p.Blind() {
		// Nothing starts. Applied, the refusals go in the ledger.
		if !con.DryRun() {
			plan.Apply(ctx, p, fl.Agents, fl.World.Observed, fl.deps(ctx, nil))
		}
		return settled(blindEnd()), false, nil
	}
	if con.DryRun() {
		return dryRan("nothing started"), false, nil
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
		return 0, true, meantStarts(p)
	case from != nil:
		code = endedAs(*from)
	}
	if untaken(code) {
		return code, false, nil
	}
	toldPaused(p)
	return settled(code), false, nil
}

// meantStarts is who p would start.
func meantStarts(p plan.Plan) []string {
	var who []string
	for _, a := range p.Actions {
		if a.Starts() {
			who = append(who, a.Agent)
		}
	}
	return who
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

// readyFor is the machine made ready for p: every step still missing for a
// person's start, and the plugin alone for a worker's round, an agent's start,
// whose fleet is registered and whose session may not start the Engine, or a
// plan that read too little to start anything.
func readyFor(ctx context.Context, fl *crew, p plan.Plan) error {
	if commandOf(ctx) == nil && agentEnv() == "" && !p.Blind() {
		return readyForStart(ctx, fl)
	}
	if err := pluginFor(fl, p); err != nil { //nolint:contextcheck // the registry bounds its own wait on the Engine
		return fmt.Errorf("could not write skein's plugin: %w", err)
	}
	return nil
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
	return closed(ctx, ui.Done(startedAll(fl, p, started)))
}

// rosterRuns is a start that left nothing down.
const rosterRuns = "the roster runs"

// startedAll is how a start that held nothing back ends: with the agents it
// left paused, and what starts one, and with none started, why: where an
// earlier plan of this start meant to start agents that run now, who they are.
func startedAll(fl *crew, p plan.Plan, started int) string {
	paused, run := 0, 0
	for _, a := range p.Actions {
		o := fl.World.Observed[a.Agent]
		switch {
		case leftPaused(a):
			paused++
		case !o.Dead && o.State.Running():
			run++
		}
	}
	switch {
	case started > 0 && paused > 0:
		return fmt.Sprintf("started %d; %s", started, pausedStay(paused))
	case started > 0:
		return fmt.Sprintf("started %d; %s", started, rosterRuns)
	case paused > 0:
		return "nothing was started: " + pausedStay(paused)
	case len(fl.meant) > 0 && allRun(fl, fl.meant):
		who := strings.Join(fl.meant, ", ")
		return who + map[bool]string{true: " was", false: " were"}[len(fl.meant) == 1] + " started while this was planned; " + rosterRuns
	case run > 0:
		return "nothing was started: " + plural(run, "agent runs", "agents run") + " already"
	}
	return "nothing was started: no agent was due to start"
}

// allRun is whether each of who runs.
func allRun(fl *crew, who []string) bool {
	return !slices.ContainsFunc(who, func(name string) bool {
		o := fl.World.Observed[name]
		return o.Dead || !o.State.Running()
	})
}

// leftPaused is whether a leaves its agent paused.
func leftPaused(a plan.Action) bool { return a.Do == plan.Leave && a.Reason == plan.ParkedNote }

// pausedStay is n agents left paused, and the line that starts one.
func pausedStay(n int) string {
	return plural(n, "agent is", "agents are") + " paused; " + names.Expand(names.Tool+" {start} NAME") + " starts one"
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
