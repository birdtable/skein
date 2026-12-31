package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/view/read"
)

// askedRows are a fleet's rows that note each read asked of them.
type askedRows struct {
	door.Rows
	asked []string
}

func (a *askedRows) Queued(context.Context, string) ([]spec.Queued, error) {
	a.asked = append(a.asked, "queue")
	return nil, nil
}

func (a *askedRows) OpenNotices(context.Context, string) ([]spec.Notice, error) {
	a.asked = append(a.asked, "notices")
	return nil, nil
}

func (a *askedRows) HeldStarts(context.Context, string, string) ([]spec.HostQueued, error) {
	a.asked = append(a.asked, "held")
	return nil, nil
}

func (a *askedRows) AgentStates(context.Context, string) ([]spec.AgentState, error) {
	a.asked = append(a.asked, "agents")
	return nil, nil
}

func (a *askedRows) AgentsShown(context.Context, string) ([]spec.AgentShown, error) {
	a.asked = append(a.asked, "shown")
	return nil, nil
}

// The rows of the Engine's own state folder that its fleets' loops write and
// read are reached with no socket to ask, an owned fleet's alone, as at the
// door: a fleet it does not own is refused, and a fleet with no database has
// no event.
//
// What it costs when this fails: a loop asks its own Engine over its socket,
// which keeps no data once its read routes are gone.
func TestTheEnginesOwnFleetRowsNeedNoSocket(t *testing.T) { //nolint:paralleltest // serial: it sets the process's wiring
	state := isolate.TempDir(t) // no socket recorded here, so a call over it fails
	acme := &askedRows{}
	rows := &ownRows{}
	rows.hand(func(context.Context, string, bool) (door.Rows, error) { return nil, nil })
	rows.handOwned(func(_ context.Context, fleet string) (door.Rows, error) {
		if fleet != "acme" {
			return nil, door.ErrNotOwned
		}
		return acme, nil
	})
	wireFleetRows(rows, state)

	ctx := t.Context()
	_, queueErr := cmd.EngineRows(state).Queued(ctx, "acme")
	_, noticeErr := cmd.EngineNotices(state).OpenNotices(ctx, "acme")
	_, heldErr := cmd.EngineHostQueue(state).HeldStarts(ctx, "acme", "box")
	_, agentsErr := cmd.EngineReads(state).AgentStates(ctx, "acme")
	_, shownErr := cmd.EngineShown(state).AgentsShown(ctx, "acme")
	if err := errors.Join(queueErr, noticeErr, heldErr, agentsErr, shownErr); err != nil {
		t.Fatalf("an owned fleet's rows: %v", err)
	}
	if want := []string{"queue", "notices", "held", "agents", "shown"}; !slices.Equal(acme.asked, want) {
		t.Errorf("asked of acme's rows: %v, want %v", acme.asked, want)
	}
	if _, err := cmd.EngineRows(state).Queued(ctx, "other"); !errors.Is(err, door.ErrNotOwned) {
		t.Errorf("a fleet not owned: %v, want refused as not owned", err)
	}
	if _, _, err := read.FactRows(state).FactsHeld(ctx, "acme", spec.FactNote{}.ID, spec.FactRead{}); !errors.Is(err, spec.ErrNoFacts) {
		t.Errorf("rows that keep no facts: %v, want that said", err)
	}
	now := time.Now()
	if got, err := cmd.EngineReads(state).EventsOfKind(ctx, "acme", spec.SpoolSessionEnd, now, now); err != nil || len(got) != 0 {
		t.Errorf("events of a fleet with no database: %v, %v; want none", got, err)
	}
}
