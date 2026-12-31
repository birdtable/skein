package cmd

// What engine stop counts before it stops the Engine: every running agent
// of every fleet the Engine keeps and every project registered on this
// machine, one the launcher does not hold among them.

import (
	"context"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/projectscope"
	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// machineFleets is owned and then each registered project the Engine does
// not keep, by its file. A registered project whose file is gone, or names
// another project, refuses the stop: what it runs can't be read. One whose
// file can't be read is counted without it (readBlind).
func machineFleets(d paths.Dirs, owned []spec.EngineFleet) ([]spec.EngineFleet, int) {
	projects, err := projectscope.Registered(d)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("the Engine was not stopped: the fleets on this machine could not be read: %v", err))
	}
	all := append([]spec.EngineFleet(nil), owned...)
	seen := map[string]bool{}
	for _, f := range owned {
		seen[f.File] = true
	}
	for _, p := range projects {
		switch {
		case seen[p.File]:
		case p.Status != projectscope.OK && p.Status != projectscope.Unreadable:
			return nil, stillRuns("what " + p.Name + " runs is unread: its file does not open: " + p.File +
				". Mend it, or where the fleet is gone " + names.Expand(names.Tool+" {forget} "+p.Name+"") + " drops it")
		default:
			all = append(all, spec.EngineFleet{Name: p.Name, File: p.File})
		}
	}
	return all, 0
}

// A busyFleet is a fleet with agents that run or may: held by its
// launcher, outside it, where skein closes nothing (R3), or unread.
type busyFleet struct {
	name, file            string
	held, outside, unread []string
}

// engineNotStopped is what a refused engine stop left undone.
const engineNotStopped = "the Engine was not stopped"

// unreadState is an agent skein read no state for.
func unreadState(o plan.Observed) bool {
	return o.State == statecontract.Unknown || o.State == ""
}

// mayRun is whether an agent has a session, or may: one that can't be
// read counts, never as none (R5), but for one whose process is gone.
func mayRun(o plan.Observed) bool {
	if o.Launching || o.BoundRuns || len(o.Holding) > 0 {
		return true
	}
	return !o.Dead && (o.Held || o.State.Running() || unreadState(o) && !o.Gone)
}

// agentsRunning is each of fleets that has an agent that may run, and apart
// from those each with no readable roster that may have one. A fleet that
// can't be read is a failure, never a fleet with none. owned is the fleets
// the Engine keeps, and undone what an unread fleet leaves undone.
func agentsRunning(ctx context.Context, d paths.Dirs, owned, fleets []spec.EngineFleet, undone string) ([]busyFleet, []blindFleet, int) {
	var out []busyFleet
	var blind []blindFleet
	for _, f := range fleets {
		if rosterless(d, f.File) { //nolint:contextcheck // the registry bounds its own wait on the Engine
			if b := readBlind(ctx, d, f, engineKeeps(owned, f.File)); len(b.running) > 0 || b.untold != "" {
				blind = append(blind, b)
			}
			continue
		}
		fl, code := startFleet(ctx, f.File)
		if fl == nil {
			return nil, nil, code
		}
		fl.read(ctx)
		if why := fl.World.Unread + fl.World.NoList; why != "" {
			return nil, nil, ending.As(ending.Failed, ui.Die("%s: what %s runs could not be read: %s", undone, f.Name, why))
		}
		b := busyFleet{name: f.Name, file: f.File}
		for _, a := range fl.Agents {
			switch o := fl.World.Observed[a.Name]; {
			case !mayRun(o):
			case o.Held && !o.Dead:
				b.held = append(b.held, a.Name)
			case unreadState(o):
				b.unread = append(b.unread, a.Name)
			default:
				b.outside = append(b.outside, a.Name)
			}
		}
		if len(b.held)+len(b.outside)+len(b.unread) > 0 {
			out = append(out, b)
		}
	}
	return out, blind, 0
}

// engineKeeps is whether one of owned has the roster at file.
func engineKeeps(owned []spec.EngineFleet, file string) bool {
	return slices.ContainsFunc(owned, func(f spec.EngineFleet) bool { return f.File == file })
}

// namedRunning is each of busy's fleets with the agents of it that pick
// takes, as one line says them; "" for none.
func namedRunning(busy []busyFleet, pick func(busyFleet) []string) string {
	var parts []string
	for _, b := range busy {
		if n := pick(b); len(n) > 0 {
			parts = append(parts, b.name+"'s "+strings.Join(n, ", "))
		}
	}
	return strings.Join(parts, "; ")
}

func everyRunning(b busyFleet) []string {
	return append(append(append([]string(nil), b.held...), b.outside...), b.unread...)
}

// sayRunning prints each of busy's agents, one a line under its fleet's name,
// with where it runs where skein can't close it, and is how many they are.
func sayRunning(busy []busyFleet) int {
	n := 0
	for _, b := range busy {
		for _, of := range []struct {
			names []string
			says  string
		}{{b.held, "running"}, {b.outside, "running outside its launcher"}, {b.unread, "may run: what it does is unread"}} {
			for _, a := range of.names {
				con.Info("%s %s", con.Column(b.name+"/"+a, 24), con.Note(of.says))
				n++
			}
		}
	}
	return n
}

func stillRuns(why string) int {
	return ending.As(ending.Refused, ui.End(ui.Refused(engineNotStopped+": "+why).Because(reasons.CauseAgentsRunning)))
}

// agentsFirst is what a stop does about the machine's agents before the
// Engine stops.
func agentsFirst(ctx context.Context, d paths.Dirs, o EngineStopOptions, owned []spec.EngineFleet) int {
	if o.Park && o.WithAgents {
		return ending.As(ending.Usage, ui.Die("engine stop takes --pause-first or --with-agents, not both"))
	}
	fleets, code := machineFleets(d, owned)
	if code != 0 {
		return code
	}
	if o.Park {
		return parkFirst(ctx, d, owned, fleets)
	}
	return standFirst(ctx, d, o.WithAgents, o.Yes, owned, fleets)
}

// standDownFleet stops a fleet's agents, as stop does.
var standDownFleet = Stop //nolint:gochecknoglobals // a seam the tests set

// standFirst is engine stop's answer to running agents: without with, a
// refusal naming them; with it, each stood down as stop does it, after the
// word stop typed or --yes. An agent outside its launcher refuses before
// anything is asked. A fleet with no readable roster can't have an agent
// stood down: with it, its agents are left open and the plan says so.
// 0 once nothing runs, or on a dry run that would.
func standFirst(ctx context.Context, d paths.Dirs, with, yes bool, owned, fleets []spec.EngineFleet) int {
	busy, blind, code := agentsRunning(ctx, d, owned, fleets, engineNotStopped)
	if code != 0 || len(busy)+len(blind) == 0 {
		return code
	}
	if !with {
		return refuseRunning(busy, blind)
	}
	if out := namedRunning(busy, func(b busyFleet) []string { return b.outside }); out != "" {
		return stillRuns(out + " run outside their launcher, where " + names.Tool + " closes nothing: end them where they were started")
	}
	if unread := namedRunning(busy, func(b busyFleet) []string { return b.unread }); unread != "" {
		return stillRuns(unread + " may run: what they do is unread, so none is stood down. " + names.Tool + " " + names.Status + " says why")
	}
	ask := planStand(busy, blind)
	if con.DryRun() {
		return 0
	}
	if !yes {
		if !CanAsk() {
			return because(reasons.CauseNeedsYes, ending.As(ending.Usage, ui.Die("--with-agents would %s, and there is no terminal here to ask on: pass --yes", ask)))
		}
		if ok, _ := con.ConfirmName(ask, "stop", "--yes"); !ok {
			return stillRuns("the word stop was not typed, so no agent was stopped")
		}
	}
	for _, b := range busy {
		if code := standDownFleet(StopOptions{File: b.file, Names: b.held}); code != 0 {
			con.Info("%s", con.Attn("the Engine was not stopped and is still up: not every agent of "+b.name+" was stopped, and those stopped before stay stopped"))
			return code
		}
	}
	left, _, code := agentsRunning(ctx, d, owned, fleets, engineNotStopped)
	if code != 0 || len(left) == 0 {
		return code
	}
	return stillRuns("still running: " + namedRunning(left, everyRunning))
}

// refuseRunning is engine stop's refusal without --with-agents: it lists each
// of busy's agents, and says what blind may run and the line that stops it
// anyway.
func refuseRunning(busy []busyFleet, blind []blindFleet) int {
	anyway := names.Expand(names.Tool + " engine stop --with-agents")
	var why []string
	if len(busy) > 0 {
		why = append(why, plural(sayRunning(busy), "agent runs", "agents run")+". Stop what runs first, or "+anyway+" stands them down and then stops it")
	}
	if len(blind) > 0 {
		why = append(why, blindWords(blind)+". "+anyway+" stops it all the same, leaving "+leftOpenBlind(blind)+" open")
	}
	return stillRuns(strings.Join(why, "; "))
}

// planStand says what --with-agents does, and returns it as the question
// asks it.
func planStand(busy []busyFleet, blind []blindFleet) string {
	all := namedRunning(busy, everyRunning)
	ask := "stop " + all + " and the Engine"
	if all != "" {
		con.Change("stop %s, then the Engine", all)
	}
	if len(blind) == 0 {
		return ask
	}
	con.Info("%s", con.Attn(blindWords(blind)))
	left := "leave " + leftOpenBlind(blind) + " open"
	con.Change("%s, every tool call of theirs refused", left)
	if all != "" {
		return "stop " + all + ", " + left + " and stop the Engine"
	}
	return left + " and stop the Engine"
}
