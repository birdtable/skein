package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/plan"
)

// endRound ends a worker's round through loop.End: its turn goes first
// (release), then the notes a send left while the round held it are handed
// to the agents' hooks, nudged the memory of them kept across rounds, and
// last, outside the turn, the Engine's prune when it is due (pruneRound),
// at once where a start in p, or a job, began to wait on the disk floor
// since the last, as waits remembers p's across rounds.
func endRound(ctx context.Context, release func(), fl *crew, nudged loop.Nudges, p plan.Plan, waits prune.Waits) {
	nudged.End(release, fl.Dirs, fl.Roster.Project, loop.Running(fl.Agents, fl.World.Observed), fl.withYou, con.Info)
	pruneRound(ctx, fl, waits.Round(p, fl.Now()))
}
