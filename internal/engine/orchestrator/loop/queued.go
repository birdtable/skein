package loop

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Queued records that project's agent's start was held for why, or admitted:
// a spool line through the build's spec.SpoolAppend, given to events as well,
// nil giving it none. A line that can't be written is dropped, since the run
// log holds the hold too.
func Queued(d paths.Dirs, events spec.EngineEvents, project string, now func() time.Time) func(ctx context.Context, agent, why string, admitted bool) {
	return func(ctx context.Context, agent, why string, admitted bool) {
		kind := spec.SpoolQueueHeld
		if admitted {
			kind = spec.SpoolQueueAdmitted
		}
		_ = spec.SpoolAppend(context.WithoutCancel(ctx), d.State, events, spec.SpoolEvent{TS: now(), Project: project, Agent: agent, Kind: kind, Src: "reconcile", //nolint:errcheck // the run log holds it too
			Data: map[string]any{"why": why}})
	}
}
