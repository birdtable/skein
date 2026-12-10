package engineclient

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
)

// slowOpen is a keeper whose fleet has no database yet: the first write makes it, and
// that takes longer than a call from memory does.
type slowOpen struct{ *rowsKeeper }

func (k slowOpen) Ledger(ctx context.Context, fleet string, write bool) (door.Rows, error) {
	if write {
		<-time.After(Timeout + time.Second/2)
	}
	return k.rowsKeeper.Ledger(ctx, fleet, write)
}

// A write the Engine answers only after it has made the fleet's database, which a loaded
// machine takes past a call from memory's limit, is answered and kept, not given up on:
// a start that can't record its config refuses (R4), so the first write after an Engine
// starts must outwait the first open.
//
// What it costs when this fails: a first `up` or `start` on a slow disk or a busy runner
// fails with "context deadline exceeded" on the Engine's socket, though the Engine is up.
func TestAFirstWriteWaitsForTheFleetsDatabaseToBeMade(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := &rowsKeeper{}
	d, err := door.Open(t.Context(), door.Dir(state), slowOpen{k})
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	if err := AtSocket(state).RecordLine(t.Context(), "acme", []byte(`{"a":1}`)); err != nil {
		t.Fatalf("the first write, behind the fleet's first open: %v", err)
	}
	if len(k.recorded) != 1 {
		t.Errorf("the line was kept %d times, want once", len(k.recorded))
	}
}
