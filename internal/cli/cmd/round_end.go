package cmd

import (
	"github.com/birdtable/skein/internal/app/lifecycle"
)

// nudged is, for each project this process watches, the count of notes each
// idle agent was last nudged for, so a hook that never takes them is not
// written to every round.
var nudged = map[string]map[string]int{}

// endRound ends a watch's round: the lock goes first, and then the notes a
// send left while the round held it are handed to their agents' hooks, with
// no lock taken for that (#3579).
func endRound(round interface{ Release() error }, fl *crew) {
	_ = round.Release() //nolint:errcheck // the lock goes with the process anyway
	if nudged[fl.f.Project] == nil {
		nudged[fl.f.Project] = map[string]int{}
	}
	running := map[string]string{}
	for _, a := range fl.agents {
		if o := fl.world.Observed[a.Name]; o.Held && !o.Dead {
			running[a.Name] = string(o.State)
		}
	}
	for _, line := range lifecycle.NudgeIdle(fl.dirs, fl.f.Project, running, nudged[fl.f.Project], fl.withYou) {
		con.Info("%s", line)
	}
}
