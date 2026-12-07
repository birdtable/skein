package cmd

// stop --all and stop --team, the fleet stood down (R3):
// every running agent asked at once, since each stand-down takes minutes,
// then each closed as stop NAME closes one, leaves before the leads they
// report to. Each agent goes through stop's own steps (beginStop, askStop,
// settled, closeStopped), so a fleet's stand-down is N of stop NAME's.

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// StopFleet stands every running agent down, or o.Team's.
func StopFleet(o StopOptions) int {
	fl, code := stopsFleet(o)
	if fl == nil {
		return code
	}
	if _, ok := fl.Roster.Teams[o.Team]; o.Team != "" && !ok {
		return ending.As(ending.Usage, ui.Die("%s has no team called %s", fl.Roster.Project, o.Team))
	}
	ctx := context.Background()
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
	agents, code = stopTargets(fl, o, agents)
	if code != 0 {
		return code
	}
	agents = leavesFirst(agents)
	targets := make([]string, 0, len(agents))
	for _, a := range agents {
		targets = append(targets, a.Name)
	}
	if code := mayAct(fl, names.Stop, targets...); code != 0 {
		return code
	}
	if code := fl.talkRefuses(ledger.WithYouStop, targets...); code != 0 {
		return code
	}
	again := fleetStopLine(o)
	var hold []string
	for _, a := range agents {
		if !a.Instance {
			hold = append(hold, a.Name)
		}
	}
	by := names.Stop + " --all"
	if len(o.Names) > 0 {
		by = names.Stop + " " + strings.Join(o.Names, " ")
	}
	if o.Team != "" {
		by = names.Stop + " --team " + o.Team
	}
	if code := holdStopped(ctx, fl, hold, by); code != 0 {
		return code
	}
	tally := fleetTally{held: hold, dirs: fl.Dirs}

	// What is not running is said and left; an exited process's pane is
	// closed as stop NAME closes it.
	var asking []stopping
	var gone []string
	for _, a := range agents {
		s, step, code := beginStop(ctx, fl, a)
		switch step {
		case stopGone:
			gone = append(gone, a.Name)
			tally.down = append(tally.down, a.Name)
		case stopPane:
			tally.panes++
			tally.down = append(tally.down, a.Name)
		case stopOutside:
			tally.refuse(a.Name, outsideWhy(fl, a.Name))
		case stopFailed:
			tally.fail(a.Name, ui.Died, code)
		default:
			asking = append(asking, s)
		}
	}
	if len(gone) > 0 {
		con.Info("%s", con.Note("not running: "+strings.Join(gone, ", ")))
	}
	if con.DryRun() {
		for _, s := range asking {
			dryStop(ctx, s)
		}
		return ui.End(ui.NeedsYou(fmt.Sprintf("dry run, nothing asked: %s to stand down, %d not running",
			plural(len(asking), "agent", "agents"), len(gone)), again))
	}
	pending := map[string]stopping{}
	for i := range asking {
		if code := askStop(fl, &asking[i]); code != 0 {
			tally.fail(asking[i].name, ui.Died, code)
			continue
		}
		pending[asking[i].name] = asking[i]
	}
	closeLeavesFirst(ctx, fl, agents, pending, waitOr(o.Wait), &tally)
	return tally.end(len(gone), again, fl.Roster.Project)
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
	deadline, unheard := asked.Add(wait), asked.Add(min(deliverWait, wait))
	for len(pending) > 0 {
		for _, a := range agents {
			s, ok := pending[a.Name]
			if !ok || reportsPending(a.Name, parent, pending) {
				continue
			}
			why, ok := settled(fl, a.Name, s.r)
			bound, over := pastBound(fl, s, deadline, unheard, wait)
			switch {
			case ok:
				con.Info("%s", con.Note(why))
				out := closeStopped(ctx, fl, s)
				if out.closed {
					clearAccountBy(fl.Dirs, fl.Roster.Project, a.Name)
				}
				tally.add(a.Name, out)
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
	closed, ended, panes int
	// refused are the agents left running, each with R3's words or the
	// failure, in the order they ended.
	refused []string
	code    int
	// held are the agents the stop holds from the watch, in the stop's
	// order, and down the ones it ended or found not running: the rest of
	// held still run.
	held, down []string
}

func (t *fleetTally) add(name string, out stopOutcome) {
	switch {
	case out.closed:
		if out.stood {
			t.closed++
		} else {
			t.ended++
		}
		t.down = append(t.down, name)
	case out.code == ending.Code(ending.Refused):
		t.refuse(name, "left running: "+out.why+" (R3)")
	default:
		t.fail(name, out.why, out.code)
	}
}

func (t *fleetTally) refuse(name, why string) {
	t.refused = append(t.refused, name+"  "+why)
	t.code = ending.Code(ending.Refused)
}

func (t *fleetTally) fail(name, why string, code int) {
	t.refused = append(t.refused, name+"  "+why)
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
	for _, r := range t.refused {
		con.Info("%s", con.Attn(r))
	}
	ui.End(ui.NeedsYou(summary, again+" asks the rest again"))
	return t.code
}

// leavesFirst is agents in the reporting tree's order from the bottom: the
// deepest first, the roster's order among equals, so a lead is closed after
// the agents that report to it.
func leavesFirst(agents []plan.Agent) []plan.Agent {
	parent := map[string]string{}
	for _, a := range agents {
		parent[a.Name] = a.Parent
	}
	depth := func(name string) int {
		d := 0
		for seen := map[string]bool{}; parent[name] != "" && !seen[name]; d++ {
			seen[name] = true
			name = parent[name]
		}
		return d
	}
	out := slices.Clone(agents)
	slices.SortStableFunc(out, func(x, y plan.Agent) int { return depth(y.Name) - depth(x.Name) })
	return out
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
		return applyLine(names.Expand(names.Tool + " {stop} " + strings.Join(o.Names, " ") + " --apply"))
	}
	if o.Team != "" {
		return applyLine(names.Expand(names.Tool + " {stop} --team " + o.Team + " --apply"))
	}
	return applyLine(names.Expand(names.Tool + " {stop} --all --apply"))
}

// stoppedFile is the project's stop holds.
func stoppedFile(d paths.Dirs, p string) (string, error) { return projectFile(d, p, "stopped.json") }

// holdStopped holds agents down from the plan, by the command by, so a
// running up --apply --watch leaves them stopped until up --apply or
// start releases them. A dry run says it would; an apply says what
// it held once the stop's outcome is known (heldNote).
func holdStopped(ctx context.Context, fl *crew, agents []string, by string) int {
	if len(agents) == 0 {
		return 0
	}
	if con.DryRun() {
		con.Info("%s", con.Note("would hold "+strings.Join(agents, ", ")+" down until "+releaseLine()+": a running watch would leave "+them(agents)))
		return 0
	}
	// A watch's round reads the holds and then what runs: a hold written
	// between the two, and a close landing before the second, read as an
	// agent down and not held, which the round starts again. The round
	// lock keeps the hold out of any round under way.
	round := oneRound(ctx, fl.Dirs, fl.Roster.Project)
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	if err == nil {
		err = plan.HoldStopped(path, agents, by, fleetNow())
	}
	_ = round.Release() //nolint:errcheck // the lock goes with the process anyway
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not hold %s down from the watch, so nothing was asked: %v", strings.Join(agents, ", "), err))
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
	list := strings.Join(agents, ", ")
	if down {
		con.Info("%s", con.Note("held "+list+" down until "+releaseLine()+": a running watch leaves "+them(agents)+notes))
		return
	}
	is, they, end := "is", "it", "ends"
	if len(agents) > 1 {
		is, they, end = "are", "they", "end"
	}
	con.Info("%s", con.Note(list+" "+is+" not closed, and "+is+" held: once "+they+" "+end+", a running watch leaves "+them(agents)+" down until "+releaseLine()+notes))
}

// them is the pronoun for agents.
func them(agents []string) string {
	if len(agents) == 1 {
		return "it"
	}
	return "them"
}

func releaseLine() string { return names.Expand(names.Tool + " {up} --apply") }

// releaseStopped lets agents go from the stop holds, every one when nil:
// up --apply and start --apply are a person asking for them back.
func releaseStopped(fl *crew, agents []string) int {
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	var holds map[string]plan.Stop
	var out []string
	if err == nil {
		holds, err = plan.ReadStopped(path)
	}
	if err == nil {
		out, err = plan.ReleaseStopped(path, agents)
	}
	if err != nil {
		return ending.As(ending.Failed, ui.Die("could not release the stops that hold agents down: %v", err))
	}
	var stopped, parked []string
	for _, a := range out {
		if holds[a].Reason == plan.Parked {
			parked = append(parked, a)
		} else {
			stopped = append(stopped, a)
		}
	}
	if len(stopped) > 0 {
		con.Change("release %s, held down by a stop", strings.Join(stopped, ", "))
	}
	if len(parked) > 0 {
		con.Change("release %s, parked", strings.Join(parked, ", "))
	}
	return 0
}

// parkedHold is whether a park holds name: start reads it before it
// releases the hold, so the start it makes is the resume the park promised.
func parkedHold(fl *crew, name string) bool {
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	if err != nil {
		return false
	}
	holds, err := plan.ReadStopped(path)
	return err == nil && holds[name].Reason == plan.Parked
}

// holdStopped marks each agent a stop holds down, with why, for the plan.
func (fl *crew) holdStopped() error {
	path, err := stoppedFile(fl.Dirs, fl.Roster.Project)
	if err != nil {
		return err
	}
	holds, err := plan.ReadStopped(path)
	if err != nil {
		return err
	}
	// The watch never releases a hold, so its rounds name what does: a
	// person's up --apply, not the up --apply --watch they just ran.
	again := names.Expand(names.Tool+" {up} --apply") + " starts it again"
	if fl.Watching {
		again = "the watch leaves it down; " + names.Expand(names.Tool+" {up} --apply") + ", without --watch, starts it again"
	}
	for i, a := range fl.Agents {
		h, ok := holds[a.Name]
		switch {
		case ok && h.Reason == plan.Asleep:
			// Stood down idle: down, it is on-demand, and start
			// NAME wakes it.
			fl.Agents[i].Asleep, fl.Agents[i].OnDemand, fl.Agents[i].AsleepAt = true, true, h.At
			fl.Agents[i] = fl.counted(fl.Agents[i])
		case ok && h.Reason == plan.Parked:
			// Closed at its prompt: down, it is on-demand, and its
			// next start resumes it.
			fl.Agents[i].Parked, fl.Agents[i].OnDemand = true, true
			fl.Agents[i] = fl.counted(fl.Agents[i])
		case ok:
			fl.Agents[i].Stopped = fmt.Sprintf("held down by %s at %s: %s",
				names.Expand(names.Tool+" "+h.By), clock.HM(h.At), again)
			// up --apply lifts the hold before it plans, so its dry run
			// counts the agent as the start it will be (#341).
			fl.Agents[i].Releases = fl.Releases && !fl.Watching && act.Load() == nil // a stop made since the hand-off stands
		}
	}
	return nil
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
	return "", "stop --all runs in an agent session (" + short(sid) + ") that no agent of the roster holds, so it cannot tell whether it would stand itself down: name the agents to stop instead"
}

// stopTargets narrows agents to the names o gives, or leaves out the caller
// of --all.
func stopTargets(fl *crew, o StopOptions, agents []plan.Agent) ([]plan.Agent, int) {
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
	return agents, 0
}
