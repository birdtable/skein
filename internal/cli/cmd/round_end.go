package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
)

// endRound ends a worker's round through loop.End: its turn goes first
// (release), then the notes a send left while the round held it are handed
// to the agents' hooks, nudged the memory of them kept across rounds, and
// last, outside the turn, the Engine's prune when due (pruneRound), handed to
// bg to run beside the round: at once for onDisk, the starts the round queued on the disk floor.
func endRound(ctx context.Context, release func(), fl *crew, nudged loop.Nudges, onDisk []string, bg *beside.Runner) {
	nudged.End(release, fl.Dirs, fl.Roster.Project, loop.Running(fl.Agents, fl.World.Observed), fl.withYou, con.Info)
	pruneRound(ctx, fl, onDisk, bg)
}
