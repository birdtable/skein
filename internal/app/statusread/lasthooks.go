package statusread

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/facts/unsent"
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
		rows, err := l.Read(ctx, project, sessions, from, to)
		if err != nil {
			return nil
		}
		return rows
	}
}

// Read is For's rows with why there are none, for a caller that says it
// (R5). A session with an event that has no row yet (facts/unsent) has none
// of its rows read. With no reader wired there is nothing to ask.
func (l LastHooks) Read(ctx context.Context, project string, sessions []string, from, to time.Time) ([]spec.LastHook, error) {
	if l.Reads == nil {
		return nil, nil
	}
	// read before and after the rows: a file taken in during the read is one
	// the rows may not hold, and so is one written during it
	before, err := unsent.Sessions(l.State, project)
	if err != nil {
		return nil, fmt.Errorf("the events with no row yet could not be listed: %w", err)
	}
	rows, err := inTime(ctx, func(ctx context.Context) ([]spec.LastHook, error) {
		return l.Reads(l.State).LastHooks(ctx, spec.LastHooksAsk{Project: project, Sessions: sessions,
			Kinds: state.HookKinds, After: state.HookAfter, From: from, To: to})
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", engineSilent, err)
	}
	after, err := unsent.Sessions(l.State, project)
	if err != nil {
		return nil, fmt.Errorf("the events with no row yet could not be listed: %w", err)
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r spec.LastHook) bool { return before[r.Session] || after[r.Session] }), nil
}

// engineSilent begins the reason when the Engine is why there are no rows.
const engineSilent = "skein-engine did not answer"
