package cmd

import (
	"context"
	"maps"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
)

// endRound ends a worker's round through loop.End: its turn goes first
// (release), then the notes a send left while the round held it are handed
// to the agents' hooks, nudged the memory of them kept across rounds, and
// last, outside the turn, the Engine's prune when due (pruneRound), handed to
// bg to run beside the round: at once for onDisk, the starts the round queued on the disk floor. It returns when the prune is to be looked at again.
func endRound(ctx context.Context, release func(), fl *crew, nudged loop.Nudges, onDisk []string, bg *beside.Runner) time.Time {
	running := loop.Running(fl.Agents, fl.World.Observed)
	maps.DeleteFunc(running, func(agent, _ string) bool { return !fl.readNow(agent) })
	nudged.End(ctx, release, loop.Idle{Dirs: fl.Dirs, Project: fl.Roster.Project, Running: running, WithYou: fl.withYou}, fl.out().Info)
	return pruneRound(ctx, fl, onDisk, bg)
}
