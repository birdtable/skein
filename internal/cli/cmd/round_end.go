package cmd

import (
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
)

// endRound ends a watch's round through loop.End: the lock goes first, and
// then the notes a send left while the round held it are handed to their
// agents' hooks, with no lock taken for that.
func endRound(round interface{ Release() error }, fl *crew) {
	loop.End(round, fl.dirs, fl.f.Project, loop.Running(fl.agents, fl.world.Observed), fl.withYou, con.Info)
}
