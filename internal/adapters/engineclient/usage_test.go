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

// The client's ask for a fleet's tokens reaches the engine whole, its
// windows with it, and the rows come back; a fleet it does not own is
// ErrEngineNotOwned.
//
// What it costs when this fails: skein fleet usage sums another window than the
// roster sets, or reads a fleet that is not the engine's as one that spent
// nothing.
func TestTheClientReadsAFleetsUsage(t *testing.T) {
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
	q := spec.UsageAsk{Project: "acme", Day: to.Add(-24 * time.Hour), Week: to.Add(-7 * 24 * time.Hour), To: to}

	got, err := c.Usage(t.Context(), q)
	want := spec.AgentTokens{Agent: "acme", Day: q.Day.Unix(), Week: q.Week.Unix(), WeekUnread: to.Unix()}
	if err != nil || len(got.Agents) != 1 || got.Agents[0] != want {
		t.Errorf("Usage: %+v %v, want %+v", got, err, want)
	}
	q.Project = "other"
	if _, err := c.Usage(t.Context(), q); !errors.Is(err, spec.ErrEngineNotOwned) {
		t.Errorf("Usage of a fleet not owned: %v, want ErrEngineNotOwned", err)
	}
}
