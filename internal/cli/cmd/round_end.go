package cmd

import (
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
)

// endRound ends a worker's round through loop.End: its turn goes first
// (release), then the notes a send left while the round held it are handed
// to the agents' hooks, nudged the memory of them kept across rounds.
func endRound(release func(), fl *crew, nudged loop.Nudges) {
	nudged.End(release, fl.Dirs, fl.Roster.Project, loop.Running(fl.Agents, fl.World.Observed), fl.withYou, con.Info)
}
