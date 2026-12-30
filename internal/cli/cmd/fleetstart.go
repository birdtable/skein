package cmd

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// StartOptions are start's argument and flags.
type StartOptions struct {
	File, Name, Branch string
	// Names are the agents to start where more than one is named, and Team
	// has every agent of one team started, in place of Name.
	Names []string
	Team  string
	// Fresh starts a new session though one could be resumed.
	Fresh bool
	// PastLimit lifts the account limit's hold on this start.
	PastLimit bool
	// Account puts this start on an account, a label or auto, in place of
	// the roster's pin.
	Account string
	// run is every agent of the run this start is one of, nil for a start by
	// itself (startSeveral).
	run []string
}

// Start starts one declared agent, or several, each inside the checks on a
// start (R4), from a person's or an agent's own shell.
func Start(o StartOptions) int {
	if o.Team != "" || len(o.Names) > 0 {
		return startSeveral(rootCtx(), o)
	}
	return startIn(rootCtx(), o)
}

// startIn is Start for the caller, and in the environment, ctx carries.
func startIn(ctx context.Context, o StartOptions) int { //nolint:gocognit // as on main; the signature only takes the run's context
	if code := personsFlags(ctx, o.PastLimit, o.Account); code != 0 {
		return code
	}
	if o.Branch != "" {
		return ending.As(ending.Failed, ui.Die("--branch waits for skein to make worktrees: check the branch out in its folder, then start it"))
	}
	fl, code := startsFleet(ctx, o)
	if fl == nil {
		return code
	}
	fl.PastLimit, fl.Account, fl.tree.run = o.PastLimit, o.Account, o.run
	if code := startable(fl, o.Name); code != 0 {
		return code
	}
	if code := mayAct(ctx, fl, names.VerbStart, o.Name); code != 0 {
		return code
	}
	parked := parkedHold(ctx, fl, o.Name)
	if !con.DryRun() {
		if code := liftHolds(ctx, fl, []string{o.Name}, false); code != 0 {
			return code
		}
		defer fl.round(ctx)()
	}
	p, a, code := startPlan(ctx, fl, o, parked)
	if code != 0 {
		return code
	}
	room := ""
	if !a.Starts() && a.Do != plan.Leave && !heldBack(a) && !strings.HasPrefix(a.Reason, guard.LimitMark) {
		// Parking frees no account, so a limit's hold has no room line.
		var landed bool
		if room, landed = makeRoom(ctx, fl, p, a.Agent); landed {
			// the parks made for it landed: plan once more, and start it now
			con.Info("%s", strings.TrimPrefix(room, "; "))
			if p, a, code = startPlan(ctx, fl, o, parked); code != 0 {
				return code
			}
			p.Actions = slices.DeleteFunc(p.Actions, func(x plan.Action) bool { return x.Do == plan.Park })
		}
	}
	var own owning
	if !heldBack(a) {
		if own, code = ownsWith(ctx, fl, fl.asked(o.Name)); code != 0 {
			return code
		}
	}
	keep := stepsFor(p, o.Name)
	keep.Warnings = append(fl.homeWrites(ctx, keep), fl.beside(ctx, keep)...)
	if con.DryRun() {
		toldPlan(saidPlan(fl, keep))
		sayReadings(a)
	}
	switch {
	case a.Do == plan.Leave:
		toldLeft(o.Name, a.Reason)
		if state, runs := strings.CutPrefix(a.Reason, runningMark); runs {
			con.Info("%s   already running, %s.  talk to it: %s", o.Name, stateFor(fl, o.Name, state), con.Action(names.Tool+" "+names.Open+" "+o.Name))
			tellEnding(ctx, ui.Done(o.Name+" is already running, "+state)) // a round of the Engine's started it since the caller's plan
			return own.after(ctx, fl, o.Name, 0)
		}
		return own.after(ctx, fl, o.Name, closed(ctx, ui.Done(leftLine(o.Name, a.Reason))))
	case heldBack(a) && con.DryRun() && !p.Blind(): // a blind plan fails, as fleet start's dry run does
		return dryRan(fmt.Sprintf("nothing started: %s would be refused: %s", o.Name, a.Reason))
	case heldBack(a):
		return ending.As(ending.KindOf(a.Code), closed(ctx, ui.Refused(fmt.Sprintf("%s was not started: %s", o.Name, a.Reason))))
	case !a.Starts():
		return own.after(ctx, fl, o.Name, queuedStart(ctx, fl, a, room))
	}
	printPlan(keep)
	if err := pluginFor(fl, keep); err != nil {
		return ui.Die("could not write skein's plugin: %v", err)
	}
	if con.DryRun() {
		return dryRan("nothing started")
	}
	return own.after(ctx, fl, o.Name, handOrApply(ctx, fl, names.VerbStart, startArgs(o), keep, func() int { return applyPlan(ctx, fl, keep, nil) }))
}

// queuedStart is start's answer for a start a guard holds, a: its queue
// place and why, room, the room made for it, and the idle agents whose pause
// would make more. It did what it could, exit 0: the start happens by itself.
// A hold by a check that could not be read is no such wait: the start is
// refused, failed, naming what was not read (R4).
func queuedStart(ctx context.Context, fl *crew, a plan.Action, room string) int {
	lost := ""
	if !con.DryRun() {
		lost = logQueued(ctx, fl, a)
	}
	if !con.DryRun() && a.Code == ending.Code(ending.Failed) {
		return ending.As(ending.KindOf(a.Code), closed(ctx, ui.Refused(fmt.Sprintf("%s is %s: %s%s%s%s", a.Agent, a.QueuedAt(), a.Reason, a.Asked(), lost, room)).Because(reasons.CauseQueued)))
	}
	idle := idleRoom(fl, a)
	is, says, when := a.QueuedAt(), "queued", "It starts by itself"
	if con.DryRun() { // which queued nothing
		is, says, when = "would be queued", "would be queued", "It would start by itself"
	}
	if frees(a.Guard) {
		when += " when room frees"
	}
	sayUnder(a.Agent, says+": "+limitWords(fl, a)+a.Asked()+lost+room+". "+when+".")
	if len(idle) > 0 {
		con.Log("")
	}
	for i, x := range idle {
		label := ""
		if i == 0 {
			label = "make room now"
		}
		con.Info("%s%s%s", con.Column(label, 17), con.Column(con.Action(nextLine(names.Tool+" "+names.Park+" "+x.name)), 40), con.Note(x.says))
	}
	if con.DryRun() {
		return dryRan("nothing started")
	}
	tellEnding(ctx, ui.StoppedAt(fmt.Sprintf("%s: %s is %s: %s", startedWords(0, 1), a.Agent, is, a.Reason), when).Because(reasons.CauseQueued))
	return because(reasons.CauseQueued, 0)
}

// saidPlan is p with each start a guard holds told in limitWords, so --json
// gives the reason the text does.
func saidPlan(fl *crew, p plan.Plan) plan.Plan {
	p.Actions = slices.Clone(p.Actions)
	for i, a := range p.Actions {
		if a.Do == plan.Queued || a.Do == plan.Wait {
			p.Actions[i].Reason = limitWords(fl, a)
		}
	}
	return p
}

// limitWords is why a waits, as a person reads it: the counted limit it meets,
// whose it is and its count, and any other hold in the guard's own words.
func limitWords(fl *crew, a plan.Action) string {
	who := plan.Named(fl.Agents, a.Agent)
	of := map[string]string{guard.NameCap: fl.Roster.Project, guard.NameShare: who.Team, guard.NameKind: who.Kind, guard.NameMachine: ""}
	whose, counted := of[a.Guard]
	if !counted {
		return a.Reason
	}
	for _, v := range a.Verdicts {
		if v.Guard == a.Guard && v.Refused && v.Level != nil {
			return words.FullLimit{Guard: a.Guard, Of: whose, Used: v.Level.Used, Max: v.Level.Max, Kept: v.Level.Kept}.String()
		}
	}
	return a.Reason
}

// stateFor is state, with how long name has been in it where it is idle or
// working and that was read: the plan's world holds an idle one's, and the
// reading the count line took a working one's.
func stateFor(fl *crew, name, state string) string {
	at := time.Time{}
	switch state {
	case string(contract.Idle):
		at = fl.World.Observed[name].IdleSince
	case string(contract.Working):
		at = countedWorking(fl.Dirs, fl.Roster.Project, name)
	}
	if at.IsZero() {
		return state
	}
	return state + " " + agoWords(fl.Now().Sub(at))
}

// sayUnder says text beside name, its next lines under its first.
func sayUnder(name, text string) {
	sayBeside(name, len(name)+3, 0, text)
}

// sayBeside says text beside name in a column width wide, its next lines hang
// further in than its first. Each line is printed by itself: the console shows
// a newline inside an argument as \n and breaks the line at its own margin.
func sayBeside(name string, width, hang int, text string) {
	in := width + hang
	for i, l := range strings.Split(con.Wrap(in+2, text), "\n") { // 2 is Info's own indent
		if i == 0 {
			con.Info("%s%s", con.Column(name, width), l)
			continue
		}
		con.Info("%s%s", strings.Repeat(" ", in), strings.TrimLeft(l, " "))
	}
}

// logQueued writes a's queued line to the run log, and returns what its
// start's line adds when the log could not take it, "" when it did.
func logQueued(ctx context.Context, fl *crew, a plan.Action) (lost string) {
	// why it waits, as up's round logs it, with any --fresh and --account it keeps
	if err := ledger.AppendContext(ctx, fl.Dirs, ledger.Line{Project: fl.Roster.Project, Agent: a.Agent, Action: ledger.Queued, Reason: a.Reason, By: callerOf(ctx), Fresh: a.Fresh, Account: a.AccountPin}); err != nil && !a.Fresh && a.AccountPin == "" {
		lost = fmt.Sprintf("; the run log could not take its queued line (%v)", err)
	} else if err != nil {
		flags, then := "--fresh", "resumes"
		if a.AccountPin != "" {
			flags = "--account " + a.AccountPin
			then = "follows the roster's account"
			if a.Fresh {
				flags, then = "--fresh --account "+a.AccountPin, "resumes on the roster's account"
			}
		}
		lost = fmt.Sprintf("; its %s could not be written to the run log (%v), so the start that runs it %s: run %s again once it has room", flags, err, then, names.Expand(names.Tool+" {start} "+a.Agent+" "+flags))
	}
	return lost
}

// frees is whether another agent's end makes room at the guard called name.
func frees(name string) bool {
	return slices.Contains([]string{guard.NameCap, guard.NameShare, guard.NameKind, guard.NameMachine, guard.NameMemory}, name)
}

// An idleAgent is one whose pause makes room, and for how long it has idled.
type idleAgent struct{ name, says string }

// idleRoom is the idle agents of fl whose pause makes room for a's start, the
// one idle the shortest first, as the page lists them: any at the cap or the machine's limits, its team's at a
// share and its kind's at a kind's max; never its own lead, which it waits
// for, nor another agent of the same run. None where its guard frees nothing.
func idleRoom(fl *crew, a plan.Action) []idleAgent {
	if !frees(a.Guard) {
		return nil
	}
	who := plan.Named(fl.Agents, a.Agent)
	var found []plan.Agent
	for _, x := range fl.Agents {
		if x.Name == who.Name || x.Name == who.Parent || slices.Contains(fl.tree.run, x.Name) || !fl.World.Observed[x.Name].HeldIdle() ||
			a.Guard == guard.NameShare && x.Team != who.Team || a.Guard == guard.NameKind && x.Kind != who.Kind {
			continue
		}
		found = append(found, x)
	}
	since := func(x plan.Agent) time.Time { return fl.World.Observed[x.Name].IdleSince }
	slices.SortStableFunc(found, func(x, y plan.Agent) int { return shortestIdle(since(x), since(y)) })
	out := make([]idleAgent, 0, len(found))
	for _, x := range found {
		says := "idle, since when is unread"
		if at := since(x); !at.IsZero() {
			says = "idle for " + agoWords(fl.Now().Sub(at))
		}
		out = append(out, idleAgent{x.Name, says})
	}
	return out
}

// shortestIdle orders two agents idle since a and b as the page lists them, the
// shortest idle first, and one whose time is unread, zero, last. What skein
// parks by itself is the longest idle (internal/plan).
func shortestIdle(a, b time.Time) int {
	if a.IsZero() != b.IsZero() {
		return a.Compare(b) * -1
	}
	return b.Compare(a)
}

// makeRoom is what a queued start adds to its line: the agents the
// plan parks for it, which the start parks (what a dry run lists), and
// a park that is refused, an agent gone busy since the plan, said so;
// landed is whether a park landed, after which start plans again.
func makeRoom(ctx context.Context, fl *crew, p plan.Plan, name string) (words string, landed bool) {
	var parks []plan.Action
	for _, a := range p.Actions {
		if a.Do == plan.Park && strings.Contains(a.Reason, " "+name+" waits on ") {
			parks = append(parks, a)
		}
	}
	if len(parks) == 0 {
		return "", false
	}
	who := make([]string, len(parks))
	for i, a := range parks {
		who[i] = a.Agent
	}
	if con.DryRun() {
		return "; room would be made by pausing " + strings.Join(who, ", "), false
	}
	var parked, refused []string
	for _, r := range plan.Apply(ctx, plan.Plan{Project: p.Project, Actions: parks}, fl.Agents, fl.World.Observed, fl.deps(ctx, nil)) {
		if r.Err != "" {
			refused = append(refused, r.Agent+" ("+r.Err+")")
			continue
		}
		parked = append(parked, r.Agent)
	}
	out := ""
	if len(parked) > 0 {
		out += "; room is being made by pausing " + strings.Join(parked, ", ")
	}
	if len(refused) > 0 {
		out += "; not paused: " + strings.Join(refused, ", ") + ", so it stays queued"
	}
	return out, len(parked) > 0
}
