package engineclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The client's ask for a fleet's last hook events reaches the engine whole
// and its rows come back; a fleet it does not own is ErrEngineNotOwned.
//
// What it costs when this fails: status asks for other sessions or another
// span, or reads a fleet that is not the engine's as one with no events.
func TestTheClientReadsAFleetsLastHookEvents(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	d, err := door.Open(t.Context(), door.Dir(state), &rowsKeeper{rows: map[string]spec.AgentState{}})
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
	to := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	q := spec.LastHooksAsk{Project: "acme", Sessions: []string{"s1"}, Kinds: []string{"turn.end"}, After: []string{"tool.after"}, From: to.Add(-time.Hour), To: to}

	got, err := c.LastHooks(t.Context(), q)
	want := spec.LastHook{Session: "s1", Agent: "hub", Kind: "turn.end", Why: "tool.after", At: to, After: true}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Errorf("LastHooks: %+v %v, want %+v", got, err, want)
	}
	q.Project = "other"
	if _, err := c.LastHooks(t.Context(), q); !errors.Is(err, spec.ErrEngineNotOwned) {
		t.Errorf("LastHooks of a fleet not owned: %v, want ErrEngineNotOwned", err)
	}
}
