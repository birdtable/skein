package cmd

// The starts this machine holds, which the Engine's worker writes after each
// round's rows. A write that fails is said, and the rounds go on (R9).

import (
	"context"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineHostQueue is the client of the held starts of skein-engine's socket
// in a state folder: nil holds none, as in a test that sets none.
var EngineHostQueue func(state string) spec.EngineHostQueue //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// heldAfter writes the starts the applied round p of c left this machine
// holding.
func heldAfter(ctx context.Context) func(c *crew, p plan.Plan) {
	var told ui.Told
	return func(c *crew, p plan.Plan) {
		if EngineHostQueue == nil || Engine.Hold == nil {
			return
		}
		r := loop.HostRoundOf(p)
		r.Machine, r.At = c.Rows.SentAs(), c.Now()
		told.Tell(con.Info, Engine.Hold(ctx, EngineHostQueue(c.Dirs.State), r),
			"the starts this machine holds were not written, which the next round tries again: %s", "the held starts are written again")
	}
}
