package cmd

// The Engine's worker's agent_state rows: each round, what the round read
// of each agent, and its plan's queue and timer, sent to skein-engine's
// socket for its one writer to commit, and this machine's chain anchored. A
// failure of either is said, and the rounds go on (R9).

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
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
	return agentrows.New(EngineRows(fl.Dirs.State), fl.Roster.Project, spool.LocalMachine())
}

// rowsAfter is told each watch round's end. Where the crew *fl has a
// sender, so in the Engine's worker, the chain is anchored when due, and
// where the round applied its plan its rows are sent, its queue and its
// timer among them, and then what the machine was given and
// the starts it holds.
func rowsAfter(ctx context.Context, fl **crew) func(string, plan.Plan, error) {
	var rows, chain ui.Told
	give, hold := givenAfter(ctx, lifecycle.NewRecorder(spec.Wired)), holdsAfter(ctx)
	return func(_ string, p plan.Plan, err error) {
		c := *fl
		if c.Rows == nil {
			return
		}
		if ctx.Err() == nil {
			failed := anchoring.Fleet{Setting: anchorSetting(c.Roster.Anchoring()), Project: c.Roster.Project, Machine: c.Rows.SentAs(), State: c.Dirs.State, Now: c.Now}.Run(ctx)
			chain.Tell(con.Info, failed, "the chain was not anchored, and the next round tries again: %s", "the chain's anchoring works again")
		}
		if err == nil {
			failed := c.Rows.After(ctx, c.Now(), loop.Sights(c.Agents, c.World.Observed, c.Roster.Launcher), loop.QueueOf(p), plan.Floor)
			rows.Tell(con.Info, errors.Join(failed...), "the Engine was not sent the round's rows, which the next round sends again: %s", "the Engine is sent the round's rows again")
			give(c)
			hold(c, p)
		}
	}
}

// anchorSetting is the roster's [record] anchor as anchoring runs it: no
// kind where a is nil.
func anchorSetting(a *formation.Anchoring) anchoring.Setting {
	if a == nil {
		return anchoring.Setting{}
	}
	return anchoring.Setting{Kind: a.Kind(), To: a.To, Every: a.Interval()}
}
