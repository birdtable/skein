package cmd

// The Engine's worker's agent_state rows: each round, what the round read
// of each agent, and its plan's queue and timer, sent to skein-engine's
// socket for its one writer to commit, and this machine's chain anchored. A
// failure of either is said, and the rounds go on (R9).

import (
	"context"
	"errors"
	"slices"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// EngineRows is the client of the writes of skein-engine's socket in a
// state folder, as the Engine's worker sends its fleet's rows: nil sends
// none, as in a test that sets none.
var EngineRows func(state string) spec.EngineRows //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// workerRows is the sender of the rows of fl, the Engine's worker's fleet,
// with its rounds' cost told from cost, nil where none is wired.
func workerRows(ctx context.Context, fl *crew, cost *engine.Rounds) loop.RowSender {
	if EngineRows == nil {
		return nil
	}
	return rowsAndMemory(ctx, fl, cost)
}

// rowsAfter is told each watch round's end. Where the crew *fl has a
// sender, so in the Engine's worker, the chain is anchored when due, and
// where the round applied its plan its rows are sent, its queue and its
// timer among them, and then what the machine was given and
// the starts it holds. A round of some agents sends the rows of those, and
// leaves the anchoring, what the machine was given and the memory sample to
// the next round of the whole fleet.
func rowsAfter(ctx context.Context, fl **crew) func(string, plan.Plan, error) {
	var rows, chain ui.Told
	give, hold, sample := givenAfter(ctx, lifecycle.NewRecorder(spec.Wired)), holdsAfter(ctx), sampleAfter(ctx)
	return func(_ string, p plan.Plan, err error) {
		c := *fl
		if c.Rows == nil {
			return
		}
		whole := len(c.of) == 0
		if ctx.Err() == nil && whole {
			failed := anchoring.Fleet{Setting: anchoring.Setting(c.Roster.Anchoring().Setting()), Project: c.Roster.Project, Machine: c.Rows.SentAs(), State: c.Dirs.State, Now: c.Now}.Run(ctx)
			chain.Tell(con.Info, failed, "the chain was not anchored, and the next round tries again: %s", "the chain's anchoring works again")
		}
		if err == nil {
			// a sight is a sign of life: only of an agent the round read
			seen := slices.DeleteFunc(loop.Sights(c.Agents, c.World.Observed, c.Roster.Launcher), func(s spec.AgentSight) bool { return !c.readNow(s.Agent) })
			failed := c.Rows.After(ctx, c.Now(), seen, loop.QueueOf(p), plan.Floor)
			rows.Tell(con.Info, errors.Join(failed...), "the Engine was not sent the round's rows, which the next round sends again: %s", "the Engine is sent the round's rows again")
			if whole {
				give(c)
			}
			hold(c, p)
			if whole {
				sample(c)
			}
		}
	}
}
