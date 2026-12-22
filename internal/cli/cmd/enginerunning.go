package cmd

// What engine stop counts before it stops the Engine: every running agent
// of every fleet the Engine keeps and every project registered on this
// machine, one the launcher does not hold among them.

import (
	"context"
	"strings"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// machineFleets is owned and then each registered project the Engine does
// not keep, by its file. A registered project whose file does not open
// names no agent to read, so it is said and left out.
func machineFleets(d paths.Dirs, owned []spec.EngineFleet) ([]spec.EngineFleet, int) {
	projects, err := registry.Registered(d)
	if err != nil {
		return nil, ending.As(ending.Failed, ui.Die("the Engine was not stopped: the projects on this machine could not be read: %v", err))
	}
	all := append([]spec.EngineFleet(nil), owned...)
	seen := map[string]bool{}
	for _, f := range owned {
		seen[f.File] = true
	}
	for _, p := range projects {
		switch {
		case seen[p.File]:
		case p.Status != registry.OK:
			con.Info("%s", con.Attn(p.Name+"'s agents are not counted: its file does not open: "+p.File))
		default:
			all = append(all, spec.EngineFleet{Name: p.Name, File: p.File})
		}
	}
	return all, 0
}

// A busyFleet is a fleet with agents running: held by its launcher, or
// outside it, where skein closes nothing (R3).
type busyFleet struct {
	name, file    string
	held, outside []string
}

// agentsRunning is each of fleets that has an agent running. A fleet that
// can't be read is a failure, never a fleet with none.
func agentsRunning(ctx context.Context, fleets []spec.EngineFleet) ([]busyFleet, int) {
	var out []busyFleet
	for _, f := range fleets {
		fl, code := startFleet(f.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
		if fl == nil {
			return nil, code
		}
		fl.read(ctx)
		if why := fl.World.Unread + fl.World.NoList; why != "" {
			return nil, ending.As(ending.Failed, ui.Die("the Engine was not stopped: what %s runs could not be read: %s", f.Name, why))
		}
		b := busyFleet{name: f.Name, file: f.File}
		for _, a := range fl.Agents {
			switch o := fl.World.Observed[a.Name]; {
			case o.Dead:
			case o.Held:
				b.held = append(b.held, a.Name)
			case o.State.Running():
				b.outside = append(b.outside, a.Name)
			}
		}
		if len(b.held)+len(b.outside) > 0 {
			out = append(out, b)
		}
	}
	return out, 0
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
	return append(append([]string(nil), b.held...), b.outside...)
}

func stillRuns(why string) int {
	return ending.As(ending.Refused, ui.End(ui.Refused("the Engine was not stopped: "+why).Because(reasons.CauseAgentsRunning)))
}

// agentsFirst is what a stop does about the machine's agents before the
// Engine stops.
func agentsFirst(ctx context.Context, d paths.Dirs, o EngineStopOptions, owned []spec.EngineFleet) int {
	if o.Park && o.WithAgents {
		return ending.As(ending.Usage, ui.Die("engine stop takes --park-first or --with-agents, not both"))
	}
	fleets, code := machineFleets(d, owned) //nolint:contextcheck // the registry reads files under no context
	if code != 0 {
		return code
	}
	if o.Park {
		return parkFirst(ctx, fleets)
	}
	return standFirst(ctx, o.WithAgents, o.Yes, fleets)
}

// standFirst is engine stop's answer to running agents: without with, a
// refusal naming them; with it, each stood down as stop does it, after the
// word stop typed or --yes. An agent outside its launcher refuses before
// anything is asked. 0 once nothing runs, or on a dry run that would.
func standFirst(ctx context.Context, with, yes bool, fleets []spec.EngineFleet) int {
	busy, code := agentsRunning(ctx, fleets)
	if code != 0 || len(busy) == 0 {
		return code
	}
	if !with {
		return stillRuns("agents run: " + namedRunning(busy, everyRunning) + ". Stop them first, or " +
			names.Expand(names.Tool+" engine {stop} --with-agents --apply") + " stands them down and then stops it")
	}
	if out := namedRunning(busy, func(b busyFleet) []string { return b.outside }); out != "" {
		return stillRuns(out + " run outside their launcher, where " + names.Tool + " closes nothing: end them where they were started")
	}
	all := namedRunning(busy, everyRunning)
	con.Change("stop %s, then the Engine", all)
	if con.DryRun() {
		return 0
	}
	if !yes {
		if !CanAsk() {
			return ending.As(ending.Usage, ui.Die("--with-agents stops %s, and there is no terminal here to ask on: pass --yes", all))
		}
		if ok, _ := con.ConfirmName("stop "+all+" and the Engine", "stop", "--yes"); !ok {
			return stillRuns("the word stop was not typed, so no agent was stopped")
		}
	}
	for _, b := range busy {
		if code := Stop(StopOptions{File: b.file, Names: b.held}); code != 0 { //nolint:contextcheck // stop bounds its own wait
			return code
		}
	}
	left, code := agentsRunning(ctx, fleets)
	if code != 0 || len(left) == 0 {
		return code
	}
	return stillRuns("still running: " + namedRunning(left, everyRunning))
}
