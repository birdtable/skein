package statusread

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LastHooks is where a fleet's last hook events in skein-engine's rows are
// read from, for skein's state folder State, through the reader Reads gives.
type LastHooks struct {
	State string
	Reads func(state string) spec.EngineReads
}

// For is project's last hook events, the fleet owned by the Engine or not. An
// Engine that does not answer within EngineDeadline gives none: what was read
// without them stands, and nothing is read as idle for their lack.
func (l LastHooks) For(project string) observe.HookRows {
	return func(ctx context.Context, sessions []string, from, to time.Time) []spec.LastHook {
		rows, err := l.Read(ctx, project, sessions, from, to)
		if err != nil {
			return nil
		}
		return rows
	}
}

// Read is For's rows with why the Engine did not answer, for a caller that
// says it (R5). With no reader wired there is nothing to ask.
func (l LastHooks) Read(ctx context.Context, project string, sessions []string, from, to time.Time) ([]spec.LastHook, error) {
	if l.Reads == nil {
		return nil, nil
	}
	return inTime(ctx, func(ctx context.Context) ([]spec.LastHook, error) {
		return l.Reads(l.State).LastHooks(ctx, spec.LastHooksAsk{Project: project, Sessions: sessions,
			Kinds: state.HookKinds, After: state.HookAfter, From: from, To: to})
	})
}
