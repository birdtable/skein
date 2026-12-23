package cmd

// skein engine stop --park-first: before the Engine stops, each agent of
// its fleets that skein's launcher holds is parked, idle at its prompt,
// with its worktree and its conversation kept for its next start. Every
// agent is read before any is closed: one that can't be parked now, mid
// turn, unread or running outside the launcher, is named and stops nothing,
// neither a park nor the stop.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// parkFirst parks the running agents of fleets, listed
// above the stop as they come before it: 0 once each is parked, or on a dry run once
// each could be; otherwise what was refused has been
// said, and nothing was stopped.
func parkFirst(ctx context.Context, fleets []spec.EngineFleet) int {
	type held struct{ file, name, fleet string }
	var parks []held
	var refused []string
	for _, f := range fleets {
		fl, code := startFleet(ctx, f.File)
		if fl == nil {
			return code
		}
		if fl.read(ctx); fl.World.Unread+fl.World.NoList != "" {
			return ending.As(ending.Failed, ui.Die("the Engine was not stopped: what %s runs could not be read: %s", f.Name, fl.World.Unread+fl.World.NoList))
		}
		idle, why := parkable(fl)
		for _, name := range idle {
			parks = append(parks, held{f.File, name, f.Name})
		}
		refused = append(append(refused, why...), leftOpen(fl)...)
	}
	if len(refused) > 0 {
		return ending.As(ending.Refused, ui.End(ui.Refused("the Engine was not stopped, and no agent was parked: "+strings.Join(refused, "; ")).Because(reasons.CauseAgentsRunning)))
	}
	for _, p := range parks { // each said as it is parked, the order they are done
		if !con.DryRun() && Park(ctx, ParkOptions{File: p.file, Name: p.name, Quiet: true}) != 0 {
			return ending.As(ending.Refused, ui.End(ui.Refused("the Engine was not stopped: "+p.name+" was not parked; the agents parked before it stay parked").Because(reasons.CauseAgentsRunning)))
		}
		con.Change("park %s  %s's, idle at its prompt: its worktree and its conversation are kept for its next start", p.name, p.fleet)
	}
	return 0
}

// parkable is the agents of fl's roster a park would close, by name, and why
// each other one its launcher holds, or nothing was read of, can't be parked.
// One whose session has ended needs no park, and one that runs outside the
// launcher is leftOpen's.
func parkable(fl *crew) (idle, refused []string) {
	for _, a := range fl.Agents {
		switch o, read := fl.World.Observed[a.Name]; {
		case !read:
			refused = append(refused, a.Name+" may run, since nothing was read of it")
		case !o.Held || !mayRun(o):
		default:
			if why := fl.Unparkable(a); why != "" {
				refused = append(refused, why)
				continue
			}
			idle = append(idle, a.Name)
		}
	}
	return idle, refused
}

// leftOpen is why each session of fl's that no park closes would be left
// open by a stop of the Engine, every tool call of it refused: one that runs,
// or may run, with no launcher of skein's holding it, and one a launcher
// holds under a name the roster has no agent for.
func leftOpen(fl *crew) []string {
	var open []string
	for _, name := range slices.Sorted(maps.Keys(fl.World.Observed)) {
		switch o := fl.World.Observed[name]; {
		case o.Held && plan.Named(fl.Agents, name).Name == "":
			open = append(open, name+" is held by "+names.Tool+"'s launcher and is no agent of the roster, so it can't be parked")
		case o.Held:
		case o.State.Running():
			open = append(open, outsideWhy(fl, name))
		case o.State != contract.Unknown && mayRun(o):
			open = append(open, name+" may run outside its launcher, where "+names.Tool+" closes nothing")
		case o.State == contract.Unknown && !o.Dead:
			open = append(open, fmt.Sprintf("%s's state is unknown, so whether a session of it still runs is not known: %s", name, o.Why))
		}
	}
	return open
}

// engineStopLine is the line that applies a dry run's engine stop or restart.
func engineStopLine(again bool, o EngineStopOptions) string {
	switch {
	case again:
		return names.Expand(names.Tool + " engine {restart} --apply")
	case o.WithAgents:
		return names.Expand(names.Tool + " engine {stop} --with-agents --apply")
	case o.Park:
		return names.Expand(names.Tool + " engine {stop} --park-first --apply")
	}
	return names.Expand(names.Tool + " engine {stop} --apply")
}

// noneParked is what a stop that asked to park first adds where the Engine
// is not running: it stops nothing, and so it parks nothing.
func noneParked(park bool) string {
	if park {
		return ", so no agent was parked"
	}
	return ""
}
