package loop

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Queued records that project's agent's start was held for why, or admitted:
// a spool line, given to events as well, nil giving it none. A line that
// can't be written is dropped, since the run log holds the hold too.
func Queued(d paths.Dirs, events spec.EngineEvents, project string, now func() time.Time) func(agent, why string, admitted bool) {
	return func(agent, why string, admitted bool) {
		kind := spool.QueueHeld
		if admitted {
			kind = spool.QueueAdmitted
		}
		_ = spool.AppendSent(context.Background(), events, d, spool.Event{TS: now(), Project: project, Agent: agent, Kind: kind, Src: "reconcile", //nolint:errcheck,forbidigo // the run log holds it too; plan.Deps.Queue is given no context
			Data: map[string]any{"why": why}})
	}
}
