package cmd

// A start or a pause of several agents: names on one line, or a team. Each
// agent goes through the command for one, in turn, so one that is queued or
// refused holds back no other. A dry run of a start is one plan for them all.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// startSeveral starts each agent o names, or its team's, a lead before the
// agents under it.
func startSeveral(ctx context.Context, o StartOptions) int {
	if code := personsFlags(ctx, o.PastLimit, o.Account); code != 0 {
		return code
	}
	if o.Branch != "" {
		return ending.As(ending.Usage, ui.Die("--branch is one agent's: start that agent alone"))
	}
	if o.Team != "" && (o.Name != "" || len(o.Names) > 0) {
		return ending.As(ending.Usage, ui.Die("start takes agents' names or --team, not both"))
	}
	fl, code := startsFleet(ctx, o)
	if fl == nil {
		return code
	}
	who, code := severalOf(fl, o.Names, o.Team, startable, leadsFirst)
	if code != 0 {
		return code
	}
	if code := mayAct(ctx, fl, names.VerbStart, who...); code != 0 {
		return code
	}
	fl.PastLimit, fl.Account, fl.tree.run = o.PastLimit, o.Account, who
	if con.DryRun() {
		return dryStarts(ctx, fl, o)
	}
	o.Names, o.Team, o.run = nil, "", who
	return inTurn(ctx, who, startCame, func(name string) int {
		o.Name = name
		return startIn(ctx, o)
	})
}

// parkSeveral pauses each agent o names, or the running ones of its team, an
// agent before its lead.
func parkSeveral(ctx context.Context, o ParkOptions) int {
	if o.Team != "" && (o.Name != "" || len(o.Names) > 0) {
		return ending.As(ending.Usage, ui.Die("pause takes agents' names or --team, not both"))
	}
	fl, code := startFleet(ctx, o.File)
	if fl == nil {
		return code
	}
	who, code := severalOf(fl, o.Names, o.Team, declared, leavesFirst)
	if code != 0 {
		return code
	}
	if code := mayAct(ctx, fl, names.VerbPark, who...); code != 0 {
		return code
	}
	if o.Team != "" {
		if fl.read(ctx); fl.World.Unread != "" {
			return ending.As(ending.Failed, ui.Die("what runs could not be read: %s", fl.World.Unread))
		}
		var down []string
		who = slices.DeleteFunc(who, func(n string) bool {
			runs := mayRun(fl.World.Observed[n])
			if !runs {
				down = append(down, n)
			}
			return !runs
		})
		if len(down) > 0 {
			con.Info("%s", con.Note("not running: "+strings.Join(down, ", ")))
		}
		if len(who) == 0 {
			return ui.End(ui.Done("no agent of team " + o.Team + " is running, so none was paused"))
		}
	}
	o.Names, o.Team = nil, ""
	return inTurn(ctx, who, parkCame, func(name string) int {
		o.Name = name
		return Park(ctx, o)
	})
}

// severalOf is the agents named, or every one of team, in inOrder's order of
// the whole roster. known refuses a name the roster does not declare, before
// anything is done for any.
func severalOf(fl *crew, named []string, team string, known func(*crew, string) int, inOrder func([]plan.Agent) []plan.Agent) ([]string, int) {
	if _, ok := fl.Roster.Teams[team]; team != "" && !ok {
		return nil, ending.As(ending.Usage, ui.Die("%s has no team called %s", fl.Roster.Project, team))
	}
	for i, n := range named {
		if slices.Contains(named[:i], n) {
			return nil, ending.As(ending.Usage, ui.Die("%s is named twice", n))
		}
		if code := known(fl, n); code != 0 {
			return nil, code
		}
	}
	all := make([]plan.Agent, 0, len(fl.Roster.Agents))
	for _, a := range fl.Roster.Agents {
		parent := a.ReportsTo
		if parent == roster.Operator {
			parent = ""
		}
		all = append(all, plan.Agent{Name: a.Name, Team: a.Team, Parent: parent})
	}
	var who []string
	for _, a := range inOrder(all) {
		if team != "" && a.Team == team || slices.Contains(named, a.Name) {
			who = append(who, a.Name)
		}
	}
	if len(who) == 0 {
		return nil, ending.As(ending.Usage, ui.Die("team %s of %s has no agent", team, fl.Roster.Project))
	}
	return who, 0
}

// startable refuses, as wrong usage, a name fl's roster declares no agent by.
func startable(fl *crew, name string) int {
	if _, ok := fl.Roster.Agent(name); ok {
		return 0
	}
	msg := fmt.Sprintf("%s declares no agent called %s", fl.Roster.Project, name)
	if slices.Contains(fl.Tree.Kinds(), name) {
		msg += "; " + name + " is a kind: " + names.Expand(names.Tool+" {run} "+name)
	}
	return ending.As(ending.Usage, ui.Die("%s", msg))
}

// inTurn runs do for each agent of who, says what each came to, and ends on
// their count. came is the result of one that told none itself, by its exit
// and its cause. The exit is the first one's that fell short.
func inTurn(ctx context.Context, who []string, came func(code int, why reasons.Token) string, do func(name string) int) int {
	first, fell := 0, ui.Ending{}
	for _, name := range who {
		if e, code := turnOf(ctx, name, came, do); code != 0 && first == 0 {
			first, fell = code, e
		}
	}
	ui.Cause.Store("")
	summary, queued := tally(who)
	switch {
	case first != 0:
		if con.DryRun() {
			summary = "dry run, nothing closed: " + summary
		}
		ui.End(ui.NeedsYou(summary+"; the line of each that fell short says why", "").Because(fell.Reason()))
		return first
	case con.DryRun():
		return dryRan("nothing closed: " + summary)
	case queued:
		return ui.End(ui.StoppedAt(summary, "What is queued starts by itself.").Because(reasons.CauseQueued))
	}
	return ui.End(ui.Done(summary))
}

// turnOf is one agent's turn of inTurn: it runs do for name, says what that
// came to on a line, and hands back its ending and its exit.
func turnOf(ctx context.Context, name string, came func(code int, why reasons.Token) string, do func(name string) int) (ui.Ending, int) {
	var e ui.Ending
	code := ending.Code(ending.Failed)
	ui.Cause.Store("")
	if ctx.Err() == nil { // an interrupted run goes on to nobody else
		code = ui.Rewording(func(said ui.Ending) ui.Ending { e = said; return ui.Ending{} }, func() int { return do(name) })
	} else {
		e = ui.Failed("the run was interrupted before it")
	}
	why := e.Reason()
	if why == "" {
		why = ui.Cause.Load()
	}
	if code != 0 && e.Word() == "" {
		e = ui.Failed("the error above says why")
	}
	result, told := outcomeOf(name)
	if !told {
		result = came(code, why)
		ui.AddOutcome(name, result, why)
	}
	what := e.What()
	if code == 0 && (result == ui.ResultStarted || result == ui.ResultResumed) {
		what = runningWord // one start's closing words are of a whole fleet
	}
	if e.Word() != "" && (code != 0 || !con.DryRun()) { // a dry run's lines say it already
		con.Info("%s%s%s", con.Column(name, 20), con.Column(e.Paint(e.Word()), 11), what)
	}
	return e, code
}

// The words a line of several agents, or of a check's reading, says.
const (
	runningWord = "running"
	offWord     = "off"
)

// outcomeOf is what the run told of the agent name, and whether it told any.
func outcomeOf(name string) (string, bool) {
	for _, o := range ui.Outcomes() {
		if o.Name == name {
			return o.Result, true
		}
	}
	return "", false
}

// tally is how many of who came to what, in words, and whether any is queued.
func tally(who []string) (summary string, queued bool) {
	words := []string{runningWord, "queued", "paused", "would be paused", "left as it is", "not started", "not paused"}
	n := map[string]int{}
	for _, name := range who {
		switch r, _ := outcomeOf(name); r {
		case ui.ResultStarted, ui.ResultResumed:
			n[runningWord]++
		case ui.ResultQueued:
			n["queued"]++
		case ui.ResultParked:
			n["paused"]++
		case ui.ResultPlanned:
			n["would be paused"]++
		case ui.ResultHeld:
			n["left as it is"]++
		case ui.ResultRefused:
			n["not paused"]++
		default:
			n["not started"]++
		}
	}
	var parts []string
	for _, w := range words {
		if n[w] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[w], w))
		}
	}
	return plural(len(who), "agent", "agents") + ": " + strings.Join(parts, ", "), n["queued"] > 0
}

// startCame is what a start that told no result came to.
func startCame(code int, why reasons.Token) string {
	switch {
	case why == reasons.CauseQueued:
		return ui.ResultQueued
	case code != 0:
		return ui.ResultNotStarted
	}
	return ui.ResultStarted
}

// parkCame is what a pause that told no result came to.
func parkCame(code int, _ reasons.Token) string {
	switch {
	case code != 0:
		return ui.ResultRefused
	case con.DryRun():
		return ui.ResultPlanned
	}
	return ui.ResultParked
}

// dryStarts is the dry run of a start of fl.tree.run: their one plan.
func dryStarts(ctx context.Context, fl *crew, o StartOptions) int {
	p, code := startsPlan(ctx, fl, o.Fresh)
	if code != 0 {
		return code
	}
	p.Warnings = append(fl.homeWrites(ctx, p), fl.beside(ctx, p)...)
	p = saidPlan(fl, p)
	toldPlan(p)
	for _, a := range p.Actions {
		if a.Do == plan.Leave {
			toldLeft(a.Agent, a.Reason)
		}
	}
	printPlan(p)
	if _, code := ownsWith(ctx, fl, fl.asked(fl.tree.run[0])); code != 0 {
		return code
	}
	if p.Blind() {
		return blindEnd()
	}
	return dryRan("nothing started")
}

// startsPlan is the plan of fl.tree.run's starts, with the pauses that would make
// room for one. One plan queues every agent behind the first that does not
// fit, and a run asks for each by itself: so the ones held by a check of their
// own are set aside, and the rest planned again without them.
func startsPlan(ctx context.Context, fl *crew, fresh bool) (plan.Plan, int) {
	parked := func(name string) bool { return parkedHold(ctx, fl, name) }
	var held []plan.Action
	left := slices.Clone(fl.tree.run)
	for {
		p, code := planStarts(ctx, fl, fresh, parked, left...)
		if code != 0 {
			return p, code
		}
		own, behind := heldByTheirOwn(p, left)
		if !behind || len(own) == 0 {
			acts := slices.DeleteFunc(p.Actions, func(a plan.Action) bool { return !slices.Contains(left, a.Agent) && !makesRoomFor(a, left) })
			p.Actions = append(acts, held...)
			countPlaces(p.Actions)
			return p, 0
		}
		held = append(held, own...)
		left = slices.DeleteFunc(left, func(n string) bool {
			return slices.ContainsFunc(own, func(a plan.Action) bool { return a.Agent == n })
		})
	}
}

// heldByTheirOwn is p's actions of the agents of left that a check of their own
// holds, with the pauses that make room for them, and whether p queues any
// agent only behind another.
func heldByTheirOwn(p plan.Plan, left []string) (own []plan.Action, behind bool) {
	for _, a := range p.Actions {
		switch {
		case a.Do == plan.Queued && a.Guard == behindGuard:
			behind = true
		case a.Do == plan.Queued && slices.Contains(left, a.Agent), makesRoomFor(a, left):
			own = append(own, a)
		}
	}
	return own, behind
}

// countPlaces numbers the queued of acts again, from 1.
func countPlaces(acts []plan.Action) {
	place := 0
	for i, a := range acts {
		if a.Position > 0 {
			place++
			acts[i].Position = place
		}
	}
}

// behindGuard is the guard a plan names for a start behind another that does
// not fit yet.
const behindGuard = "queue"

// makesRoomFor is whether a is the pause of an idle agent that makes room for a
// start of one of who.
func makesRoomFor(a plan.Action, who []string) bool {
	return a.Do == plan.Park && slices.ContainsFunc(who, func(n string) bool { return strings.Contains(a.Reason, " "+n+" waits on ") })
}

// sayReadings says what each check on a's start read, in the order a start
// asks them (R4). Nothing where the plan asked none: the agent runs, or was
// set aside before its checks.
func sayReadings(a plan.Action) {
	if len(a.Verdicts) == 0 {
		return
	}
	con.Log("%s", con.Bold("checks on a start of "+a.Agent))
	for _, v := range a.Verdicts {
		says := con.Column(readingWord(v), 11)
		if v.Refused {
			says = con.Column(con.Attn(readingWord(v)), 11)
		}
		con.Info("%s%s%s", con.Column(v.Guard, 13), says, v.Reason)
	}
	con.Log("")
}

// readingWord is what v's reading comes to for the start, in a word.
func readingWord(v contract.Verdict) string {
	switch {
	case v.Unread:
		return unreadWord
	case v.Refused:
		return "holds"
	case v.Off:
		return offWord
	case v.NotApplicable:
		return "not asked"
	case v.PastLimit:
		return "past limit"
	}
	return "passes"
}
