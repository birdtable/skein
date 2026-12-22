package cmd

// skein engine stop --park-first: before the Engine stops, each agent of
// its fleets that skein's launcher holds is parked, idle at its prompt,
// with its worktree and its conversation kept for its next start. Every
// agent is read before any is closed: one that can't be parked now, mid
// turn or unread, is named and stops nothing, neither a park nor the stop.

import (
	"cmp"
	"context"
	"strings"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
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
		fl, code := startFleet(f.File) //nolint:contextcheck // the registry bounds its own wait on the Engine
		if fl == nil {
			return code
		}
		if fl.read(ctx); fl.World.Unread+fl.World.NoList != "" {
			return ending.As(ending.Failed, ui.Die("the Engine was not stopped: what %s runs could not be read: %s", f.Name, fl.World.Unread+fl.World.NoList))
		}
		for _, a := range fl.Agents {
			o := fl.World.Observed[a.Name]
			if !mayRun(o) {
				continue // no session: nothing to park
			}
			unheld := outsideLauncher(a.Name, o.Held)
			why := cmp.Or(fl.Unparkable(a), unheld)
			if why != "" {
				refused = append(refused, why)
				continue
			}
			parks = append(parks, held{f.File, a.Name, f.Name})
		}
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

// outsideLauncher is why a park refuses an agent that may run where the
// launcher holds no session of it; "" where it holds one.
func outsideLauncher(agent string, held bool) string {
	if held {
		return ""
	}
	return agent + " may run outside its launcher, where " + names.Tool + " closes nothing"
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
