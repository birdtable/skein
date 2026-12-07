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
// The fleet need not be one the Engine owns: its hooks send it their events
// all the same.
type LastHooks struct {
	State string
	Reads func(state string) spec.EngineReads
}

// For is project's last hook events as observe.HookIndex reads them. An
// Engine that does not answer within EngineDeadline adds none: what was read
// without them stands, and nothing is read as idle for their lack.
func (l LastHooks) For(project string) observe.HookRows {
	return func(ctx context.Context, sessions []string, from, to time.Time) []spec.LastHook {
		if l.Reads == nil {
			return nil
		}
		rows, err := inTime(ctx, func(ctx context.Context) ([]spec.LastHook, error) {
			return l.Reads(l.State).LastHooks(ctx, spec.LastHooksAsk{Project: project, Sessions: sessions,
				Kinds: state.HookKinds, After: state.HookAfter, From: from, To: to})
		})
		if err != nil {
			return nil
		}
		return rows
	}
}
