package statusread

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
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

// For is project's last hook events as observed.HookRows reads them, with
// why there are none: an Engine that does not answer within EngineDeadline,
// or events with no row that can't be listed. With no reader wired there is
// nothing to ask. A session with an event that has no row yet (facts/unsent)
// has none of its rows read, and an agent none from before such an event.
func (l LastHooks) For(project string) observed.HookRows {
	return func(ctx context.Context, sessions []string, from, to time.Time) ([]spec.LastHook, error) {
		if l.Reads == nil {
			return nil, nil
		}
		// read before and after the rows: a file taken in during the read
		// is one the rows may not hold, and so is one written during it
		var missing noRow
		if err := missing.add(l.State, project, to); err != nil {
			return nil, err
		}
		rows, err := inTime(ctx, func(ctx context.Context) ([]spec.LastHook, error) {
			return l.Reads(l.State).LastHooks(ctx, spec.LastHooksAsk{Project: project, Sessions: sessions,
				Kinds: contract.HookKinds, After: contract.HookAfter, Turns: contract.HookTurns, From: from, To: to})
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", engineSilent, err)
		}
		if err := missing.add(l.State, project, to); err != nil {
			return nil, err
		}
		return missing.whole(rows), nil
	}
}

// engineSilent begins the reason when the Engine is why there are no rows.
const engineSilent = spec.EngineTitle + " did not answer"

// noRow is what the events with no row say can't be read: their sessions,
// and each agent's latest one up to the moment asked about.
type noRow struct {
	sessions map[string]bool
	agents   map[string]time.Time
}

// add reads project's events with no row, up to to for the agents'.
func (n *noRow) add(dir, project string, to time.Time) error {
	sessions, err := unsent.Sessions(dir, project)
	var agents map[string]time.Time
	if err == nil {
		agents, err = unsent.Agents(dir, project, to)
	}
	if err != nil {
		return fmt.Errorf("the events with no row yet could not be listed: %w", err)
	}
	if n.sessions == nil {
		n.sessions, n.agents = map[string]bool{}, map[string]time.Time{}
	}
	maps.Copy(n.sessions, sessions)
	for a, at := range agents {
		n.later(a, at)
	}
	return nil
}

func (n *noRow) later(agent string, at time.Time) {
	if at.After(n.agents[agent]) {
		n.agents[agent] = at
	}
}

// whole is rows without those of a session with an event that has no row,
// and without an agent's rows from before such an event or such a session's
// own rows: an older session never speaks for a newer one.
func (n *noRow) whole(rows []spec.LastHook) []spec.LastHook {
	for _, r := range rows {
		if n.sessions[r.Session] {
			n.later(r.Agent, r.At)
		}
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r spec.LastHook) bool {
		return n.sessions[r.Session] || r.At.Before(n.agents[r.Agent])
	})
}
