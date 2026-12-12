package cmd

// A fleet whose agents run while the Engine does not keep it: no round
// wakes, stands down or starts them again, and no notice reaches the
// operator. status and skein engine say so on a line of their own, where
// the binary has an Engine socket.

import (
	"context"
	"slices"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// keptChannel is status's channel line for project, of agents agents and
// kinds and none to tell, r its report: where the Engine does not keep
// project while one of r's agents runs, the line that says so (notKept).
func (sr statusRead) keptChannel(project string, agents int, none bool, r *StatusReport) func(handed bool) string {
	channel := sr.channel(agents, none)
	return func(handed bool) string {
		if handed || EngineDoor == nil || !slices.ContainsFunc(r.Agents, func(a AgentStatus) bool { return a.PID != 0 }) {
			return channel(handed)
		}
		return notKept(project, "its agents run")
	}
}

// notKept is the line for project, which the Engine does not keep for
// rounds though while holds: its agents run, or its worker is on call.
func notKept(project, while string) string {
	return "the Engine does not keep " + project + " for rounds, and " + while + ": no round wakes, stands down or starts them again, and no notice reaches the operator; " +
		names.Expand(names.Tool+" {up} --apply") + " hands it over"
}

// onCallLines says each fleet of got the Engine runs a worker of and does
// not keep, its worker on call alone, and is 0.
func onCallLines(ctx context.Context, d paths.Dirs, got engine.Looked) int {
	list, err := fleets(d)
	if err != nil {
		return 0
	}
	have, err := list.Read(ctx)
	if err != nil {
		return 0
	}
	for _, f := range got.Fleets {
		if !slices.ContainsFunc(have, func(h spec.Fleet) bool { return h.Name == f.Name }) {
			con.Log("%s", con.Attn(notKept(f.Name, "its worker is on call alone")))
		}
	}
	return 0
}
