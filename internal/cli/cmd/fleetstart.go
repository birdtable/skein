package cmd

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/guard"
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
	JSON               bool
	// Fresh starts a new session though one could be resumed.
	Fresh bool
	// PastLimit lifts the account limit's hold on this start.
	PastLimit bool
	// Account puts this start on an account, a label or auto, in place of
	// the roster's pin.
	Account string
}

// Start starts one declared agent, inside the checks on a start (R4), from a
// person's or an agent's own shell.
func Start(o StartOptions) int { return startIn(rootCtx(), o) }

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
	fl.PastLimit, fl.Account = o.PastLimit, o.Account
	if o.JSON && !con.DryRun() {
		return jsonActs("add --dry-run")
	}
	if _, ok := fl.Roster.Agent(o.Name); !ok {
		msg := fmt.Sprintf("%s declares no agent called %s", fl.Roster.Project, o.Name)
		if slices.Contains(fl.Tree.Kinds(), o.Name) {
			msg += "; " + o.Name + " is a kind: " + names.Expand(names.Tool+" {run} "+o.Name)
		}
		return ending.As(ending.Usage, ui.Die("%s", msg))
	}
	if code := mayAct(ctx, fl, names.VerbStart, o.Name); code != 0 {
		return code
	}
	parked := parkedHold(fl, o.Name)
	if !con.DryRun() {
		if code := liftHolds(ctx, fl, []string{o.Name}); code != 0 {
			return code
		}
		defer fl.round(ctx)()
	}
	p, a, code := startPlan(ctx, fl, o, parked)
	if code != 0 {
		return code
	}
	room := ""
	if !a.Starts() && a.Do != plan.Leave && !heldBack(a) && !o.JSON && !strings.HasPrefix(a.Reason, guard.LimitMark) {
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
	if !o.JSON && !heldBack(a) {
		if own, code = ownsWith(ctx, fl, o.Name); code != 0 {
			return code
		}
	}
	keep := stepsFor(p, o.Name)
	keep.Warnings = append(fl.homeWrites(ctx, keep), fl.beside(ctx, keep)...)
	if o.JSON {
		return printJSON(keep) // a dry run's, whose plan says what is queued or refused
	}
	switch {
	case a.Do == plan.Leave:
		return own.after(ctx, fl, o.Name, ui.End(ui.Done(leftLine(o.Name, a.Reason))))
	case heldBack(a) && con.DryRun():
		return dryRan(fmt.Sprintf("nothing started: %s would be refused: %s", o.Name, a.Reason))
	case heldBack(a):
		return ending.As(ending.KindOf(a.Code), ui.End(ui.Refused(fmt.Sprintf("%s was not started: %s", o.Name, a.Reason))))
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
// place and why, and room, the room made for it.
func queuedStart(ctx context.Context, fl *crew, a plan.Action, room string) int {
	con.Info("%s", a.Reason)
	if con.DryRun() {
		return dryRan(fmt.Sprintf("nothing started: %s would be queued: %s%s%s", a.Agent, a.Reason, a.Asked(), room))
	}
	lost := ""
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
	return ending.As(ending.KindOf(a.Code), ui.End(ui.Refused(fmt.Sprintf("%s is %s: %s%s%s%s", a.Agent, a.QueuedAt(), a.Reason, a.Asked(), lost, room)).Because(reasons.CauseQueued)))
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
		return "; nobody is idle past its park_after yet", false
	}
	who := make([]string, len(parks))
	for i, a := range parks {
		who[i] = a.Agent
	}
	if con.DryRun() {
		return "; room would be made by parking " + strings.Join(who, ", "), false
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
		out += "; room is being made by parking " + strings.Join(parked, ", ")
	}
	if len(refused) > 0 {
		out += "; not parked: " + strings.Join(refused, ", ") + ", so it stays queued"
	}
	return out, len(parked) > 0
}
