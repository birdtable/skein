package engineclient

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// heldRows are the starts a Host holds and what their queue rows were told,
// as a fleet's writer keeps them; rowsKeeper embeds it.
type heldRows struct {
	mu   sync.Mutex
	held []spec.HostQueued
	said []string
}

// HoldStart keeps q in place of its agent's row on its machine, refusing a
// start that waits for nothing the record knows as the store does.
func (h *heldRows) HoldStart(_ context.Context, q spec.HostQueued) error {
	if q.WaitsFor != spec.WaitsForPlace && q.WaitsFor != spec.WaitsForMemory && q.WaitsFor != spec.WaitsForLogin {
		return fmt.Errorf("%w: waits for %q", spec.ErrRefusedRow, q.WaitsFor)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.held = slices.DeleteFunc(h.held, func(o spec.HostQueued) bool { return o.Agent == q.Agent && o.Machine == q.Machine })
	h.held = append(h.held, q)
	return nil
}

func (h *heldRows) HeldStarts(_ context.Context, _, machine string) ([]spec.HostQueued, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []spec.HostQueued
	for _, q := range h.held {
		if q.Machine == machine {
			out = append(out, q)
		}
	}
	return out, nil
}

func (h *heldRows) DropStart(_ context.Context, _, machine, agent string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.held = slices.DeleteFunc(h.held, func(o spec.HostQueued) bool { return o.Agent == agent && o.Machine == machine })
	return nil
}

func (h *heldRows) HoldQueued(_ context.Context, _, agent, machine string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.said = append(h.said, "held "+agent+" on "+machine)
	return nil
}

func (h *heldRows) DoneQueued(_ context.Context, _, agent string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.said = append(h.said, "done "+agent)
	return nil
}

// A start the Host holds goes to the engine whole, reads back on its
// machine alone, and is dropped; its queue row is held on that machine,
// then done. A start the record refuses is ErrRefusedRow, a fleet the
// engine does not own ErrEngineNotOwned, and a socket nothing listens on
// ErrEngineDown, on each call.
//
// What it costs when this fails: the Host holds a start the engine never
// kept, so a restart forgets it, or reads another machine's.
func TestTheClientSendsTheHeldStarts(t *testing.T) {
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
	if err := door.Record(state, d.Addr()); err != nil { // where the Engine records it
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	c := AtSocket(state)
	at := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	q := spec.HostQueued{Project: "acme", Machine: "box", Agent: "builder-2", WaitsFor: spec.WaitsForPlace, Reason: "4 of 4 places", Since: at}
	other := spec.HostQueued{Project: "acme", Machine: "other", Agent: "hub", WaitsFor: spec.WaitsForLogin, Reason: "no login", Since: at}
	for _, h := range []spec.HostQueued{q, other} {
		if err := c.HoldStart(t.Context(), h); err != nil {
			t.Fatalf("HoldStart: %v", err)
		}
	}
	got, err := c.HeldStarts(t.Context(), "acme", "box")
	if err != nil || len(got) != 1 || got[0] != q {
		t.Errorf("HeldStarts on box: %+v (%v), want %+v alone", got, err, q)
	}
	if err := c.DropStart(t.Context(), "acme", "box", "builder-2"); err != nil {
		t.Fatalf("DropStart: %v", err)
	}
	if got, err := c.HeldStarts(t.Context(), "acme", "box"); err != nil || len(got) != 0 {
		t.Errorf("HeldStarts on box after the drop: %+v (%v), want none", got, err)
	}
	if err := c.HoldQueued(t.Context(), "acme", "hub", "other"); err != nil {
		t.Fatalf("HoldQueued: %v", err)
	}
	if err := c.DoneQueued(t.Context(), "acme", "hub"); err != nil {
		t.Fatalf("DoneQueued: %v", err)
	}
	if !slices.Equal(k.said, []string{"held hub on other", "done hub"}) {
		t.Errorf("the queue rows were told %v", k.said)
	}

	bad := q
	bad.WaitsFor = "luck"
	if err := c.HoldStart(t.Context(), bad); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a start that waits for luck: %v, want ErrRefusedRow", err)
	}
	for name, cl := range map[string]struct {
		client  Client
		project string
		want    error
	}{
		"not owned": {c, "tidy", spec.ErrEngineNotOwned},
		"down":      {AtSocket(testkit.ShortDir(t)), "acme", spec.ErrEngineDown},
	} {
		h := q
		h.Project = cl.project
		_, read := cl.client.HeldStarts(t.Context(), cl.project, "box")
		for call, err := range map[string]error{
			"HoldStart":  cl.client.HoldStart(t.Context(), h),
			"HeldStarts": read,
			"DropStart":  cl.client.DropStart(t.Context(), cl.project, "box", "hub"),
			"HoldQueued": cl.client.HoldQueued(t.Context(), cl.project, "hub", "box"),
			"DoneQueued": cl.client.DoneQueued(t.Context(), cl.project, "hub"),
		} {
			if !errors.Is(err, cl.want) {
				t.Errorf("%s: %s is %v, want %v", name, call, err, cl.want)
			}
		}
	}
}
