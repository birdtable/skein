package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
)

// endRound ends a worker's round through loop.End: its turn goes first
// (release), then the notes a send left while the round held it are handed
// to the agents' hooks, nudged the memory of them kept across rounds, and
// last, outside the turn, the Engine's prune when due (pruneRound): at once for onDisk, the starts the round queued on the disk floor.
func endRound(ctx context.Context, release func(), fl *crew, nudged loop.Nudges, onDisk []string) {
	nudged.End(release, fl.Dirs, fl.Roster.Project, loop.Running(fl.Agents, fl.World.Observed), fl.withYou, con.Info)
	pruneRound(ctx, fl, onDisk)
}
