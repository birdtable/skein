package cmd

// What the fleet's agents hold of this machine, which the Engine's worker
// writes after each round. A write that fails is said, and the rounds go on
// (R9).

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineRoom is the client of the machine's room on skein-engine's socket in
// a state folder: nil writes none, as in a test that sets none.
var EngineRoom func(state string) spec.MachineRoom //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// holdsAfter writes, after the applied round p of c, the starts this machine
// holds and then what the fleet's running agents hold of it.
func holdsAfter(ctx context.Context) func(c *crew, p plan.Plan) {
	held, room := heldAfter(ctx), roomAfter(ctx)
	return func(c *crew, p plan.Plan) {
		held(c, p)
		room(c, p)
	}
}

// roomAfter writes what the agents the applied round p of c read hold.
func roomAfter(ctx context.Context) func(c *crew, p plan.Plan) {
	var told ui.Told
	return func(c *crew, p plan.Plan) {
		if EngineRoom == nil || Engine.Room == nil {
			return
		}
		// what the round read of an agent it started is from before its
		// launch: its claim on the machine's room is kept, not let go
		seen := slices.DeleteFunc(loop.Sights(c.Agents, c.World.Observed, c.Roster.Launcher), func(s spec.AgentSight) bool {
			return slices.ContainsFunc(p.Actions, func(a plan.Action) bool { return a.Agent == s.Agent && a.Starts() })
		})
		r := loop.RoomRoundOf(c.Roster.Project, c.Agents, seen, machineOf(c.Tree.Machine).Memory.Limits(), loop.QueueOf(p).Whole)
		r.Machine, r.At = c.Rows.SentAs(), c.Now()
		told.Tell(con.Info, Engine.Room(ctx, EngineRoom(c.Dirs.State), r),
			"what this machine's agents hold was not written, which the next round tries again: %s", "what the agents hold is written again")
	}
}
