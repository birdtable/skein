package cmd

import (
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
)

// endRound ends a watch's round through loop.End: the lock goes first, then the
// notes a send left while the round held it are handed to their agents' hooks,
// with no lock taken, nudged the watch's memory of them across its rounds.
func endRound(round interface{ Release() error }, fl *crew, nudged map[string]int) {
	loop.End(round, fl.Dirs, fl.Roster.Project, loop.Running(fl.Agents, fl.World.Observed), nudged, fl.withYou, con.Info)
}
