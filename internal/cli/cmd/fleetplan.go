package cmd

// plan, up, start and run: the roster against what runs, and the starts that
// close the gap, inside the start checks and in the queue's order. Each is a
// plan, printed and then applied, and under --dry-run the plan alone.

import (
	"context"
	"errors"
	"fmt"
	"slices"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// PlanOptions are fleet start's flags.
type PlanOptions struct {
	File string
	// PastLimit lifts the account limit's hold on up's first round.
	PastLimit bool
	// Account puts the agents up's rounds start on this account, a label or
	// auto, in place of the roster's pin.
	Account string
	// meant is crew.meant, carried to the plan made once more.
	meant []string
}

// runningMark opens the plan's reason for leaving an agent that runs.
const runningMark = "running, "

// leftLine is start's word on an agent its plan leaves that is not known to
// run: its reason as the plan says it.
func leftLine(name, reason string) string {
	return name + ": " + reason
}

func ordinal(n int) string {
	suffix := "th"
	switch {
	case n%100 >= 11 && n%100 <= 13:
	case n%10 == 1:
		suffix = "st"
	case n%10 == 2:
		suffix = "nd"
	case n%10 == 3:
		suffix = "rd"
	}
	return fmt.Sprintf("%d%s", n, suffix)
}

// printPlan is the plan as a person reads it: what starts through Change,
// so a dry run says "would", then the queue in order, then what is left.
func printPlan(p plan.Plan) { printPlanSince(con, p, nil) }

// printPlanSince is printPlan on to, for a watch's round, which prints a line that
// states how things stay (the counts, a leave, a queue place, a refusal, a
// warning, a sleep whose process has exited) only when the round before did
// not print it, so a watch with nothing new says nothing again. What
// a round does (a start, a park, a stand-down) is printed every time it is
// planned. It returns the lines this round held back or printed, for the
// next. before nil prints everything.
func printPlanSince(to *look.Session, p plan.Plan, before map[string]bool) map[string]bool {
	now := map[string]bool{}
	// told is whether line is new since the round before; either way the next round compares to it.
	told := func(line string) bool {
		now[line] = true
		return !before[line]
	}
	starts, held := p.Count(plan.Start, plan.Resume, plan.Restart), p.Count(plan.Queued, plan.Wait)
	counts := fmt.Sprintf(": %d to start, %d queued, %d left as they are", starts, held, p.Count(plan.Leave))
	if n := p.Count(plan.Sleep); n > 0 {
		counts += fmt.Sprintf(", %d to stand down", n)
	}
	if n := p.Count(plan.Park); n > 0 {
		counts += fmt.Sprintf(", %d to pause", n)
	}
	if n := p.Count(plan.Refused); n > 0 {
		counts += fmt.Sprintf(", %d refused", n)
	}
	if n := p.Count(plan.Blocked); n > 0 {
		counts += fmt.Sprintf(", %d blocked", n)
	}
	if told("plan " + p.Project + counts) {
		to.Log("%s", to.Bold("plan "+p.Project)+to.Note(counts))
	}
	printFindings(to, p, told)
	printActs(to, p, told)
	folds := blockedFolds(p.Actions)
	for _, a := range p.Actions {
		switch a.Do {
		case plan.Queued, plan.Wait:
			printQueued(to, a, told)
		case plan.Refused:
			if told(a.Do + " " + a.Agent + " " + a.Reason) {
				to.Info("%s%s%s", to.Column(to.Bad(a.Do), 13), to.Column(a.Agent, 20), a.Reason)
			}
		case plan.Blocked:
			printBlocked(to, a, folds, told)
		case plan.Leave:
			if told("leave " + a.Agent + " " + a.Reason) {
				to.Info("%s%s%s", to.Column(to.Note("leave"), 13), to.Column(a.Agent, 20), to.Note(a.Reason))
			}
		}
	}
	for _, w := range ui.Fold(p.Warnings) {
		if told("warning: " + w) {
			to.Info("%s", to.Attn("warning: "+w))
		}
	}
	return printNotes(to, p, told, printChanges(to, p, told, now)) // plan_changes.go
}

// printActs prints on to what p does, each act every time it is planned, but
// a sleep whose process has exited only when told says it is new.
func printActs(to *look.Session, p plan.Plan, told func(string) bool) {
	for _, a := range p.Actions {
		switch {
		case a.Do == plan.Clone:
			to.Change("clone %s", a.Reason)
		case a.Do == plan.Worktree:
			to.Change("add worktree %s", a.Reason)
		case a.Do == plan.Include:
			to.Change("%s %s", a.Do, a.Reason)
		case a.Starts():
			to.Change("%s %s  %s%s", a.Do, a.Agent, a.Reason, where(a))
		case a.Do == plan.Sleep && a.Down():
			if told(fmt.Sprintf("%s %s  %s", a.Do, a.Agent, a.Reason)) {
				to.Change("%s %s  %s", a.Do, a.Agent, a.Reason)
			}
		case a.Do == plan.Arm || a.Do == plan.Sleep || a.Do == plan.Park || a.Do == plan.Relink: // an arm named by the start it goes ahead of, as the JSON names it
			to.Change("%s %s  %s", shownDo(a.Do), a.Agent, a.Reason)
		}
	}
}

// pauseVerb is the word people read for plan.Park and names.VerbPark, whose
// values stay: they are what the Engine is asked and the JSON says.
const pauseVerb = "pause"

// shownDo is an action's verb on a plan's line.
func shownDo(do string) string {
	if do == plan.Park {
		return pauseVerb
	}
	return do
}

// where is the home and account a start or a queued one runs on, for its
// plan line: "  · home work (account-1)".
func where(a plan.Action) string {
	p := account.Place{Home: a.Home, Account: a.Account}
	if a.HomeUnread != "" {
		p.Err = errors.New(a.HomeUnread)
	}
	return "  · " + p.String()
}

// planFor reads fl and plans, with the home and account of every start and
// queued one; an unread plan has been printed, failed.
func planFor(ctx context.Context, fl *crew) (plan.Plan, int) {
	fl.aheadPhase(ctx)
	end := runcost.Trace("step fleet read")
	fl.readAndPut(ctx)
	end()
	return planRead(ctx, fl)
}

// planRead is planFor's plan of what fl has read.
// With the trace on, each of its steps is a line, "trace step plan <what>".
func planRead(ctx context.Context, fl *crew) (plan.Plan, int) {
	end := runcost.Trace("step plan make")
	world := fl.World
	world.Only = fl.tree.of
	p := plan.Make(ctx, world, fl.guards(), fl.Now())
	end()
	if p.Unread != "" {
		if fl.Watching {
			// the watch says it once for the rounds that fail alike (failedRounds)
			return p, ending.Code(ending.Failed)
		}
		return p, ending.As(ending.Failed, ui.Die("nothing can be planned: %s", p.Unread))
	}
	planStep("place", func() { place(ctx, fl, &p) })
	planStep("inbound", func() { p.Warnings = append(p.Warnings, fl.inbound(ctx)...) })
	planStep("home writes", func() { p.Warnings = append(p.Warnings, fl.homeWrites(ctx, p)...) })
	planStep("beside", func() { p.Warnings = append(p.Warnings, fl.beside(ctx, p)...) })
	planStep("bare notes", func() { p.Warnings = append(p.Warnings, fl.bareNotes(ctx)...) })
	planStep("acting as", func() { p.Warnings = append(p.Warnings, fl.actingAs(ctx, p)...) })
	p.Warnings = append(p.Warnings, fl.renamedDenies()...)
	planStep("notes", func() { p.Notes = append(append(fl.runtimeNotes(), fl.hooksNote()...), fl.probeNotes()...) })
	planStep("changes", func() {
		p.Warnings = append(append(p.Warnings, ownPluginStarts(fl.Dirs, p)...), fl.Changes(ctx, &p)...)
	})
	if fl.tree.of != nil {
		p.Changes = slices.DeleteFunc(p.Changes, func(c plan.KeyChange) bool { return !fl.tree.of(c.Agent) })
		p.Notes = append(p.Notes, fl.treeNote)
	}
	return p, 0
}

// planStep runs f, a step of a plan, its time a trace line "step plan <what>".
func planStep(what string, f func()) {
	defer runcost.Trace("step plan " + what)()
	f()
}

// place puts on each start and queued one of p the home and account it
// runs on, and on each start the folder it makes first. Every plan a
// person reads goes through it: start and run printed "home  (account
// unread)" while plan named both.
func place(ctx context.Context, fl *crew, p *plan.Plan) {
	fl.RefuseNoAccount(p)
	for i, a := range p.Actions {
		if a.Do == plan.Leave || a.Do == plan.Sleep || a.Do == plan.Park {
			continue
		}
		p.Actions[i].Home, p.Actions[i].Account = a.Acct.Home, a.Acct.Label
		if a.AcctErr != nil {
			p.Actions[i].HomeUnread = account.Pathless(a.AcctErr)
		}
	}
	fl.SignedIn(p)
	fl.Folders(ctx, p)
}

// blindEnd is the ending of a plan that refused a start because what runs
// was not read: failed.
func blindEnd() int {
	return ending.As(ending.Failed, ui.End(ui.Refused("nothing starts while claude's session list is unread. "+doctorLine)))
}

// doctorLine is where a person looks when claude can't be read.
var doctorLine = names.Expand(names.Tool+" {doctor}") + " checks claude"

// Plan prints the plan, ends on what it left undone, as every dry run does,
// and changes nothing: failed only when what runs could not be read, so
// nothing is known to start. With the Engine down it says a person's start
// would start it, which this never does.
func Plan(d paths.Dirs, o PlanOptions) int {
	fl, code := openFleet(d, o.File)
	if fl == nil {
		return code
	}
	was := con.DryRun()
	con.SetDryRun(true) // before woken, which starts the Engine otherwise
	fl, code = woken(rootCtx(), fl)
	con.SetDryRun(was)
	if fl == nil {
		return code
	}
	fl.Releases = true
	if fl.treeNote, code = keepToTree(rootCtx(), fl, names.VerbStart); code != 0 {
		return code
	}
	p, code := planFor(context.Background(), fl)
	if code != 0 {
		return code
	}
	toldPlan(p)
	con.SetDryRun(true)
	fl.moves(rootCtx())
	printPlan(p)
	_, code = ownsUp(rootCtx(), fl, p.Blind()) // says who the start leaves off
	con.SetDryRun(was)
	if code != 0 {
		return code
	}
	if p.Blind() {
		return blindEnd()
	}
	return dryRan("nothing started")
}
