package cmd

// stop --all and stop --team, the fleet stood down (R3):
// every running agent asked at once, since each stand-down takes minutes,
// then each closed as stop NAME closes one, leaves before the leads they
// report to. Each agent goes through stop's own steps (beginStop, askStop,
// settled, closeStopped), so a fleet's stand-down is N of stop NAME's.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// StopFleet stands every running agent down, or o.Team's.
func StopFleet(o StopOptions) int {
	ctx := rootCtx()
	fl, code := startFleet(ctx, o.File)
	if fl == nil {
		return code
	}
	if _, ok := fl.Roster.Teams[o.Team]; o.Team != "" && !ok {
		return ending.As(ending.Usage, ui.Die("%s has no team called %s", fl.Roster.Project, o.Team))
	}
	fl.by = fleetNow().Add(waitOr(o.Wait))
	fl.read(ctx)
	if fl.World.Unread != "" {
		return ending.As(ending.Failed, ui.Die("what runs could not be read: %s", fl.World.Unread))
	}
	var agents []plan.Agent
	for _, a := range fl.Agents {
		if o.Team == "" || a.Team == o.Team {
			agents = append(agents, a)
		}
	}
	agents, code = stopTargets(ctx, fl, o, agents)
	if code != 0 {
		return code
	}
	agents = leavesFirst(agents)
	targets := make([]string, 0, len(agents))
	for _, a := range agents {
		targets = append(targets, a.Name)
	}
	if code := mayAct(ctx, fl, names.VerbStop, targets...); code != 0 {
		return code
	}
	if code := fl.talkRefuses(ctx, ledger.WithYouStop, targets...); code != 0 {
		return code
	}
	again := fleetStopLine(o)
	var hold []string
	for _, a := range agents {
		if !a.Instance {
			hold = append(hold, a.Name)
		}
	}
	by := names.VerbStopAll
	if len(o.Names) > 0 {
		by = names.VerbStop + " " + strings.Join(o.Names, " ")
	}
	if o.Team != "" {
		by = names.VerbStop + " --team " + o.Team
	}
	tally := fleetTally{held: hold, dirs: fl.Dirs, closeBy: fl.closeOwn}
	if code, handed := fl.teamHanded(ctx, agents, teamStop{by: by, again: again, wait: waitOr(o.Wait)}, &tally); handed {
		fl.letGo(ctx, tally.down)
		return code
	}
	if code := holdFleet(ctx, fl, hold, by); code != 0 {
		return code
	}
	if fl.unheld {
		tally.held = nil
	}

	// What is not running is said and left; an exited process's pane is
	// closed as stop NAME closes it.
	var asking []stopping
	var gone []string
	for _, a := range agents {
		s, step, code := beginStop(ctx, fl, a)
		switch step {
		case stopGone:
			gone = append(gone, a.Name)
			tally.isDown(a.Name)
		case stopPane:
			tally.panes++
			tally.isDown(a.Name)
			if con.DryRun() {
				ui.AddOutcome(a.Name, ui.ResultPlanned, "")
			}
		case stopOutside:
			tally.refuse(a.Name, outsideWhy(fl, a.Name))
		case stopFailed:
			tally.fail(a.Name, s.Failed, code)
		default:
			asking = append(asking, s)
		}
	}
	if len(gone) > 0 {
		con.Info("%s", con.Note("not running: "+strings.Join(gone, ", ")))
	}
	if con.DryRun() {
		for _, s := range asking {
			tally.down = append(tally.down, s.Name)
			dryStop(ctx, s, fl.World.Observed[s.Name].State.MidTurn())
			ui.AddOutcome(s.Name, ui.ResultPlanned, "")
		}
		fl.letGo(ctx, tally.down)
		return dryRan(fmt.Sprintf("nothing asked: %s to stand down, %d not running", plural(len(asking), "agent", "agents"), len(gone)))
	}
	pending := map[string]stopping{}
	for i := range asking {
		if code := askStop(ctx, fl, &asking[i]); code != 0 {
			tally.fail(asking[i].Name, asking[i].Failed, code)
			continue
		}
		pending[asking[i].Name] = asking[i]
	}
	closeLeavesFirst(ctx, fl, agents, pending, waitOr(o.Wait), &tally)
	code = tally.end(len(gone), again, fl.Roster.Project)
	fl.letGo(ctx, tally.down)
	return code
}

// closeLeavesFirst waits for each pending stand-down to settle and ends it
// as stop NAME does, an agent only once everything reporting to it has
// ended, until wait runs out for the rest.
func closeLeavesFirst(ctx context.Context, fl *crew, agents []plan.Agent, pending map[string]stopping, wait time.Duration, tally *fleetTally) {
	parent := map[string]string{}
	for _, a := range agents {
		parent[a.Name] = a.Parent
	}
	asked := fleetNow()
	deadline, unheard := fl.by, asked.Add(min(deliverWait, wait)) // the command's wait, from its start (StopFleet)
	for len(pending) > 0 {
		for _, a := range agents {
			s, ok := pending[a.Name]
			if !ok || reportsPending(a.Name, parent, pending) {
				continue
			}
			why, ok := fl.Settled(ctx, a.Name, s.Request)
			bound, over := pastBound(fl, s, deadline, unheard, wait)
			switch {
			case ok:
				con.Info("%s", con.Note(why))
				tally.add(a.Name, tally.closeBy(ctx, s))
			case over:
				// a request no hook has read by then is one the session
				// does not hear: said now, not after the whole wait
				tally.refuse(a.Name, unsettled(ctx, fl, s, bound))
			default:
				continue
			}
			delete(pending, a.Name)
		}
		if len(pending) == 0 {
			break
		}
		<-fleetAfter(stopPoll)
		fl.read(ctx)
	}
}

// A fleetTally is how each stand-down of a fleet ended.
type fleetTally struct {
	// dirs is skein's folders, which the stop read at its start.
	dirs                 paths.Dirs
	closeBy              func(context.Context, stopping) stopOutcome // the close of one settled: the command's own, or the worker's
	closed, ended, panes int
	// refused are the agents left running, each with R3's words or the
	// failure, in the order they ended.
	refused []string
	code    int
	// unsaved is whether any was left running for work not saved (R3).
	unsaved bool
	// held are the agents the stop holds from the watch, in the stop's
	// order, and down the ones it ended or found not running: the rest of
	// held still run.
	held, down []string
}

func (t *fleetTally) add(name string, out stopOutcome) {
	switch {
	case out.Closed:
		if out.Stood {
			t.closed++
		} else {
			t.ended++
		}
		t.isDown(name)
	case out.Code == ending.Code(ending.Refused):
		t.refuse(name, r3Before+out.Why+r3After)
		if out.Unsaved {
			t.unsaved = true
			leftUp(name, reasons.CauseUnsavedWork, t.code)
		}
	default:
		t.fail(name, out.Why, out.Code)
	}
}

func (t *fleetTally) refuse(name, why string) {
	t.refused = append(t.refused, name+"  "+why)
	t.code = ending.Code(ending.Refused)
	leftUp(name, "", t.code)
}

func (t *fleetTally) fail(name, why string, code int) {
	t.refused = append(t.refused, name+"  "+why)
	leftUp(name, "", code)
	if t.code == 0 {
		t.code = code
	}
}

// end is the one summary: closed, refused with what each left unsaved, and
// not running. 75 when any was refused, as stop NAME's refusal is.
func (t *fleetTally) end(gone int, again, project string) int {
	summary := fmt.Sprintf("%d stood down clean, %d refused, %d not running", t.closed, len(t.refused), gone)
	if t.ended > 0 {
		summary += fmt.Sprintf(", %d closed after its session ended before it stood down", t.ended)
	}
	if t.panes > 0 {
		summary += fmt.Sprintf(", %s of an exited process closed", plural(t.panes, "pane", "panes"))
	}
	var down, up []string
	for _, a := range t.held {
		if slices.Contains(t.down, a) {
			down = append(down, a)
		} else {
			up = append(up, a)
		}
	}
	heldNote(down, true, plan.NotesLeft(t.dirs, project, down))
	heldNote(up, false, plan.NotesLeft(t.dirs, project, up))
	if len(t.refused) == 0 {
		return ui.End(ui.Done(summary))
	}
	return t.endRefused(summary, again)
}

// leavesFirst is agents in the reporting tree's order from the bottom: the
// deepest first, the roster's order among equals, so a lead is closed after
// the agents that report to it.
func leavesFirst(agents []plan.Agent) []plan.Agent {
	return byDepth(agents, func(x, y int) int { return y - x })
}

// leadsFirst is agents in the reporting tree's order from the top, the
// roster's order among equals.
func leadsFirst(agents []plan.Agent) []plan.Agent {
	return byDepth(agents, func(x, y int) int { return x - y })
}

// byDepth is agents sorted by how deep each stands in the reporting tree.
func byDepth(agents []plan.Agent, order func(x, y int) int) []plan.Agent {
	depth := depthIn(agents)
	out := slices.Clone(agents)
	slices.SortStableFunc(out, func(x, y plan.Agent) int { return order(depth(x.Name), depth(y.Name)) })
	return out
}

// depthIn is how many of agents an agent of them reports to, one above another.
func depthIn(agents []plan.Agent) func(name string) int {
	parent := map[string]string{}
	for _, a := range agents {
		parent[a.Name] = a.Parent
	}
	return func(name string) int {
		d := 0
		for seen := map[string]bool{}; parent[name] != "" && !seen[name]; d++ {
			seen[name] = true
			name = parent[name]
		}
		return d
	}
}

// reportsPending is whether anything that reports to name, at any depth, is
// still standing down: name's close waits for it.
func reportsPending(name string, parent map[string]string, pending map[string]stopping) bool {
	for p := range pending {
		for seen, n := map[string]bool{}, parent[p]; n != "" && !seen[n]; n = parent[n] {
			if n == name {
				return true
			}
			seen[n] = true
		}
	}
	return false
}

func fleetStopLine(o StopOptions) string {
	if len(o.Names) > 0 {
		return typedLine(names.Expand(names.Tool + " {stop} " + strings.Join(o.Names, " ")))
	}
	if o.Team != "" {
		return typedLine(names.Expand(names.Tool + " {stop} --team " + o.Team))
	}
	return typedLine(names.Expand(names.Tool + " {down}"))
}

// holdsOf is the project's stop holds, in its fleet database.
func holdsOf(d paths.Dirs, p string) plan.Holds { return plan.HoldsAt(d.State, p) }

// holdStopped holds agents down from the plan, by the command by, so the
// Engine's rounds leave them stopped until up or start releases
// them. A dry run says it would; an apply says what
// it held once the stop's outcome is known (heldNote). Where no Engine ever ran
// there is no hold to keep and no round to keep it from, so nothing is held,
// which fl says (unheld), and the stop goes on.
func holdStopped(ctx context.Context, fl *crew, agents []string, by string) int {
	return holdBy(fl, agents, func(h plan.Holds) error { return h.HoldStopped(ctx, agents, by, fleetNow()) })
}

// holdFleet is holdStopped for a fleet's stop, which keeps when and why an
// agent was off already, and says who stood down the others.
func holdFleet(ctx context.Context, fl *crew, agents []string, by string) int {
	_, who, err := asker(ctx)
	if err != nil {
		return ending.As(ending.Refused, closed(ctx, ui.Refused(err.Error())))
	}
	off := func(name string) bool {
		o := fl.World.Observed[name]
		return o.Dead || !o.Held && !o.State.Running()
	}
	return holdBy(fl, agents, func(h plan.Holds) error { return h.HoldFleet(ctx, agents, off, by, who, fleetNow()) })
}

// holdBy is a stop's hold of agents, written by put.
func holdBy(fl *crew, agents []string, put func(plan.Holds) error) int {
	if len(agents) == 0 {
		return 0
	}
	if con.DryRun() {
		con.Info("%s", con.Note(strings.Join(agents, ", ")+" would stay stopped until "+releaseLine()))
		return 0
	}
	// The hold is written before the close, which the Engine's worker makes
	// between two of its rounds: a round under way reads the agent running,
	// and the next reads it held. The fleet's one writer keeps two stops
	// at once from writing over each other.
	err := put(holdsOf(fl.Dirs, fl.Roster.Project))
	if fl.unheld = errors.Is(err, spec.ErrEngineNeverRan); err != nil && !fl.unheld {
		return ending.As(ending.Failed, ui.Die("could not mark %s stopped for the Engine's rounds, so nothing was asked: %v", strings.Join(agents, ", "), err))
	}
	return 0
}

// heldNote says what a stop's hold means for agents, held by an applied
// stop: down, they stay down; not closed (refused, unsettled or failed),
// they run on, and the hold keeps them down once they end, notes too.
func heldNote(agents []string, down bool, notes string) {
	if len(agents) == 0 {
		return
	}
	list, is, they, end, stays := strings.Join(agents, ", "), "is", "it", "ends", "stays"
	if len(agents) > 1 {
		is, they, end, stays = "are", "they", "end", "stay"
	}
	if !down {
		list += " " + is + " not closed: once " + they + " " + end + ", " + they
	}
	con.Info("%s", con.Note(list+" "+stays+" stopped until "+releaseLine()+notes))
}

func releaseLine() string { return names.Expand(names.Tool + " {up}") }

// releaseStopped lets agents go from the stop holds, every one when nil:
// up and start are a person asking for them back. back is a start of the
// fleet's: an agent an Engine stop parked is asked back, its hold let go once
// it has started.
func releaseStopped(ctx context.Context, fl *crew, agents []string, back bool) int {
	h := holdsOf(fl.Dirs, fl.Roster.Project)
	var out []string
	holds, err := h.ReadStopped() //nolint:contextcheck // the holds' calls bound their own wait
	step := "reading the holds"
	if err == nil {
		step = "taking " + heldWhom(holds, agents) + " out of the holds"
		var asked []string
		if back {
			asked, err = h.AskBack(ctx, agents)
		}
		if err == nil {
			rest := agents
			if agents != nil {
				rest = slices.DeleteFunc(slices.Clone(agents), func(a string) bool { return slices.Contains(asked, a) })
			}
			out, err = h.ReleaseStopped(ctx, rest)
			out = append(out, asked...)
			slices.Sort(out)
		}
	}
	if err != nil {
		whom := heldWhom(holds, agents)
		why := fmt.Sprintf("could not release the stops that hold %s down: %s: %v", whom, step, err)
		if commandOf(ctx) != nil {
			tell(ctx, spec.EngineActionRefused, "release "+whom, why)
		}
		return ending.As(ending.Failed, ui.Die("%s", why))
	}
	var stopped, parked, off []string
	for _, a := range out {
		switch h := holds[a]; {
		case h.Reason == plan.Parked:
			parked = append(parked, a)
		case h.For == plan.NotAsked:
			off = append(off, a)
		default:
			stopped = append(stopped, a)
		}
	}
	if len(off) > 0 {
		lifted(ctx, "release "+strings.Join(off, ", ")+", off until asked for")
	}
	if len(stopped) > 0 {
		lifted(ctx, "release "+strings.Join(stopped, ", ")+", held down by a stop")
	}
	if len(parked) > 0 {
		lifted(ctx, "release "+strings.Join(parked, ", ")+", paused")
	}
	return 0
}

// heldWhom is who a release of agents takes out of the holds, in words:
// agents by name, else the agents holds says a person stopped, else every
// agent a person stopped where the holds are not read (nil).
func heldWhom(holds map[string]plan.Stop, agents []string) string {
	if agents != nil {
		return strings.Join(agents, ", ")
	}
	var stopped []string
	for a, s := range holds {
		if !plan.Wakes(s.Reason) {
			stopped = append(stopped, a)
		}
	}
	if len(stopped) == 0 {
		return "every agent a person stopped"
	}
	slices.Sort(stopped)
	return strings.Join(stopped, ", ")
}

// parkedHold is whether a park holds name: start reads it before it
// releases the hold, so the start it makes is the resume the park promised.
func parkedHold(ctx context.Context, fl *crew, name string) bool {
	holds, err := holdsOf(fl.Dirs, fl.Roster.Project).ReadStoppedIn(ctx)
	return err == nil && holds[name].Reason == plan.Parked
}

// pickNamed is the agents the names pick, in the order given: an unknown or
// repeated name is an error naming it.
func pickNamed(fl *crew, picked []string) ([]plan.Agent, string) {
	var out []plan.Agent
	seen := map[string]bool{}
	for _, n := range picked {
		if seen[n] {
			return nil, n + " is named twice"
		}
		seen[n] = true
		i := slices.IndexFunc(fl.Agents, func(a plan.Agent) bool { return a.Name == n })
		if i < 0 {
			return nil, fl.Roster.Project + " has no agent or running instance called " + n
		}
		out = append(out, fl.Agents[i])
	}
	return out, ""
}

// callerAgent is the agent that asked for this command: SKEIN_AGENT, or the
// roster agent whose session is the one running it (an adopted session sets
// no SKEIN_AGENT). Empty with no why is a person. why is set when an agent's
// session runs the command and no agent is its own: stop --all cannot tell
// whether it would take its caller down.
func callerAgent(fl *crew) (name, why string) {
	if a := os.Getenv("SKEIN_AGENT"); a != "" {
		return a, ""
	}
	sid := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if sid == "" {
		return "", ""
	}
	for _, a := range fl.Agents {
		if sessionOf(fl, a.Name, fl.World.Observed[a.Name]) == sid {
			return a.Name, ""
		}
	}
	return "", "this fleet stop runs in an agent session (" + short(sid) + ") that no agent of the roster holds, so it cannot tell whether it would stand itself down: name the agents to stop instead"
}

// stopTargets narrows agents to the names o gives, or leaves out the caller
// of --all, and of an agent's --all every agent outside its own tree.
func stopTargets(ctx context.Context, fl *crew, o StopOptions, agents []plan.Agent) ([]plan.Agent, int) {
	if len(o.Names) > 0 {
		picked, err := pickNamed(fl, o.Names)
		if err != "" {
			return nil, ending.As(ending.Usage, ui.Die("%s", err))
		}
		return picked, 0
	}
	if !o.All {
		return agents, 0
	}
	// The caller is left out: a stop that took its own caller down would
	// end the stop. One that cannot tell who it is refuses.
	me, why := callerAgent(fl)
	if why != "" {
		return nil, ending.As(ending.Refused, ui.End(ui.Refused(why)))
	}
	if me != "" && slices.ContainsFunc(agents, func(a plan.Agent) bool { return a.Name == me }) {
		con.Info("%s", con.Note("left out: "+me+", the session that asked for this stop; stop "+me+" by name from another session"))
		agents = slices.DeleteFunc(agents, func(a plan.Agent) bool { return a.Name == me })
	}
	note, code := keepToTree(ctx, fl, names.VerbStop)
	if fl.tree.of != nil {
		con.Info("%s", con.Note(note))
		agents = slices.DeleteFunc(agents, func(a plan.Agent) bool { return !fl.tree.of(a.Name) })
	}
	return agents, code
}
