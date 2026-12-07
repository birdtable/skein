package cmd

// The Engine's worker's agent_state rows: each round, what the round read
// of each agent, and its plan's queue and timer, sent to skein-engine's
// socket for its one writer to commit. A send that fails is said, and the round goes on (R9).

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// EngineRows is the client of the writes of skein-engine's socket in a
// state folder, as the Engine's worker sends its fleet's rows: nil sends
// none, as in a test that sets none.
var EngineRows func(state string) spec.EngineRows //nolint:gochecknoglobals // the binary's wiring, as EngineDoor

// workerRows is the sender of the rows of fl, the Engine's worker's fleet,
// nil where none is wired.
func workerRows(fl *crew) loop.RowSender {
	if EngineRows == nil {
		return nil
	}
	return agentrows.New(EngineRows(fl.Dirs.State), fl.Roster.Project)
}

// rowsAfter is told each watch round's end: where the crew *fl has a
// sender and the round applied its plan, it sends the round's rows, its
// queue and its timer among them. What failed is said when it changes,
// said as gone once every send goes through, and the rounds go on.
func rowsAfter(ctx context.Context, fl **crew) func(string, plan.Plan, error) {
	say := sayOnChange("the Engine was not sent the round's rows, which the next round sends again: %s", "the Engine is sent the round's rows again")
	give := givenAfter(ctx, lifecycle.NewRecorder(spec.Wired))
	return func(_ string, p plan.Plan, err error) {
		c := *fl
		if c.Rows == nil || err != nil {
			return
		}
		give(c)
		say(errors.Join(c.Rows.After(ctx, c.Now(), loop.Sights(c.Agents, c.World.Observed, c.Roster.Launcher), loop.QueueOf(p), plan.Floor)...))
	}
}
