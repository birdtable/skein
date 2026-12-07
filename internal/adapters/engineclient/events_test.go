package engineclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// PutEvent keeps e and its payload, refusing an event with no id as the
// store does, marked ErrRefusedRow.
func (k *rowsKeeper) PutEvent(_ context.Context, e spec.SpoolEvent, payload []byte) error {
	if e.ID == "" {
		return fmt.Errorf("an event has no id: %w", spec.ErrRefusedRow)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.events = append(k.events, spec.EngineEvent{Event: e, Payload: payload})
	return nil
}

// An event goes to the engine as it is, with a payload far larger than the
// other calls' bodies may be; one of a fleet the engine does not own is
// ErrEngineNotOwned, one the record refuses ErrRefusedRow, and with no
// engine at the socket it is ErrEngineDown.
//
// What it costs when this fails: an event lost with nothing to say so, or a
// writer that cannot tell an event to send again from one never to be
// taken.
func TestTheClientSendsAnEvent(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := &rowsKeeper{rows: map[string]spec.AgentState{}}
	d, err := door.Open(t.Context(), door.Dir(state), k)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	c := AtSocket(state)
	payload := bytes.Repeat([]byte("x"), 1<<20)
	e := spec.SpoolEvent{ID: "e1", TS: time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC), Project: "acme", Agent: "hub",
		Kind: "stop", Src: "hook", DataBlob: "abc", DataBytes: len(payload)}
	if err := c.PutEvent(t.Context(), e, payload); err != nil {
		t.Fatalf("PutEvent: %v", err)
	}
	if len(k.events) != 1 {
		t.Fatalf("the engine holds %d events, want 1", len(k.events))
	}
	if got := k.events[0]; got.Event.ID != e.ID || !got.Event.TS.Equal(e.TS) || got.Event.Agent != e.Agent || got.Event.Kind != e.Kind ||
		got.Event.DataBlob != e.DataBlob || got.Event.DataBytes != e.DataBytes || !bytes.Equal(got.Payload, payload) {
		t.Errorf("the engine holds %+v and %d bytes, want %+v and %d", got.Event, len(got.Payload), e, len(payload))
	}
	other := e
	other.Project = "other"
	if err := c.PutEvent(t.Context(), other, nil); !errors.Is(err, spec.ErrEngineNotOwned) {
		t.Errorf("PutEvent of a fleet not owned: %v, want ErrEngineNotOwned", err)
	}
	noID := e
	noID.ID = ""
	if err := c.PutEvent(t.Context(), noID, nil); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("PutEvent of an event the record refuses: %v, want ErrRefusedRow", err)
	}
	if err := AtSocket(testkit.ShortDir(t)).PutEvent(t.Context(), e, nil); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("PutEvent with no engine: %v, want ErrEngineDown", err)
	}
}

// MachineEvents keeps the machine's events beside a fleet's.
func (k *rowsKeeper) MachineEvents() (spec.MachineEvents, error) { return k, nil }

// PutMachineEvents keeps events, refusing a fleet's as the store does.
func (k *rowsKeeper) PutMachineEvents(_ context.Context, events []spec.SpoolEvent) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, e := range events {
		if e.Project != "" {
			return spec.ErrRefusedRow
		}
		k.events = append(k.events, spec.EngineEvent{Event: e})
	}
	return nil
}

// The machine's events go to the engine in one request with no fleet owned;
// a fleet's among them is ErrRefusedRow, and with no engine it is
// ErrEngineDown.
//
// What it costs when this fails: the record of the outside calls never
// reaches the machine's database.
func TestTheClientSendsTheMachinesEvents(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := &rowsKeeper{rows: map[string]spec.AgentState{}}
	d, err := door.Open(t.Context(), door.Dir(state), k)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if err := door.Record(state, d.Addr()); err != nil {
		t.Fatal(err)
	}
	c := AtSocket(state)
	two := []spec.SpoolEvent{{ID: "m1", Kind: "skein.edge", Src: "edges"}, {ID: "m2", Kind: "skein.edge", Src: "edges"}}
	if err := c.PutMachineEvents(t.Context(), two); err != nil || len(k.events) != 2 {
		t.Fatalf("PutMachineEvents: %v, and the engine holds %d events, want 2", err, len(k.events))
	}
	if err := c.PutMachineEvents(t.Context(), []spec.SpoolEvent{{ID: "m3", Project: "acme"}}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a fleet's event: %v, want ErrRefusedRow", err)
	}
	if err := AtSocket(testkit.ShortDir(t)).PutMachineEvents(t.Context(), two); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("with no engine: %v, want ErrEngineDown", err)
	}
}
