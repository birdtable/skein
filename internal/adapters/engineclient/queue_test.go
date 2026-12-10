package engineclient

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	suite "github.com/birdtable/skein/internal/kernel/spec/contract"
)

// queueKeeper owns acme and tidy, their queues and timers one fake's.
type queueKeeper struct{ rowsKeeper }

func (k *queueKeeper) Rows(_ context.Context, fleet string) (door.Rows, error) {
	if fleet != "acme" && fleet != "tidy" {
		return nil, fmt.Errorf("%q is %w by this engine", fleet, door.ErrNotOwned)
	}
	return k, nil
}

// servedQueue is a client of an engine serving k at a socket of the test's
// own.
func servedQueue(t *testing.T, k door.Keeper) Client {
	t.Helper()
	state := testkit.ShortDir(t)
	d, err := door.Open(t.Context(), door.Dir(state), k)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return AtSocket(state)
}

// The Engine's client keeps the queue's port over a real socket, as the
// store behind it does, one engine for each promise.
//
// What it costs when this fails: the Orchestrator's round, through the
// client, leaves two rows of one start, or reads none it wrote.
func TestTheClientKeepsTheQueuesContract(t *testing.T) {
	t.Parallel()
	suite.QueueRows(t, func(t *testing.T) spec.QueueRows {
		t.Helper()
		return servedQueue(t, &queueKeeper{})
	})
}

// A timer set through the client is the fleet's, and a queue of a fleet
// the engine does not own is refused both ways; with no engine every call
// is ErrEngineDown.
//
// What it costs when this fails: the round's timer is set nowhere, or a
// round with the engine down says nothing of it.
func TestTheClientSetsAFleetsTimer(t *testing.T) {
	t.Parallel()
	k := &queueKeeper{}
	c := servedQueue(t, k)
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	tm := spec.Timer{Project: "acme", Name: "round", Every: time.Minute, FiresAt: at.Add(time.Minute), Action: "round", LastFiredAt: at}
	if err := c.PutTimer(t.Context(), tm); err != nil {
		t.Fatal(err)
	}
	if got, ok := k.Timer("acme", "round"); !ok || got.Every != time.Minute || !got.FiresAt.Equal(tm.FiresAt) || !got.LastFiredAt.Equal(at) {
		t.Errorf("acme's round timer is %+v (%v), want %+v", got, ok, tm)
	}
	if _, err := c.Queued(t.Context(), "other"); err == nil {
		t.Errorf("the queue of a fleet not owned: %v, want refused", err)
	}
	none := AtSocket(testkit.ShortDir(t))
	if err := none.PutQueued(t.Context(), spec.Queued{Project: "acme", Action: spec.QueueStart, Agent: "hub", State: spec.QueueWaiting, CreatedAt: at}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("PutQueued with no engine: %v, want ErrEngineDown", err)
	}
	if _, err := none.Queued(t.Context(), "acme"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("Queued with no engine: %v, want ErrEngineDown", err)
	}
	if err := none.PutTimer(t.Context(), tm); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("PutTimer with no engine: %v, want ErrEngineDown", err)
	}
}
