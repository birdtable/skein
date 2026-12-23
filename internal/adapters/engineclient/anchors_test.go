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

// A row put through the socket comes back in the state and the list, the
// head beside it, and a row the record refuses is ErrRefusedRow.
//
// What it costs when this fails: a worker's anchor is lost on the way, or
// skein fleet history --check lists none.
func TestTheClientReadsAndWritesAnchors(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	k := &rowsKeeper{rows: map[string]spec.AgentState{}, head: spec.Head{Seq: 3, Hash: "ab"}}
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
	served := make(chan error, 1)
	go func() { served <- d.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-served; err != nil {
			t.Error(err)
		}
	})
	c := AtSocket(state)

	got, err := c.AnchorState(t.Context(), "acme", "box")
	if err != nil || got.Head != k.head || got.Last != nil {
		t.Fatalf("state before any row: %+v %v", got, err)
	}
	row := spec.AnchorRow{Machine: "box", At: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC), Head: k.head, Kind: "tsa", Reason: "503"}
	if err := c.PutAnchor(t.Context(), "acme", row); err != nil {
		t.Fatal(err)
	}
	if got, err = c.AnchorState(t.Context(), "acme", "box"); err != nil || got.Last == nil || *got.Last != row {
		t.Errorf("state after: %+v %v, want last %+v", got, err, row)
	}
	if all, err := c.Anchors(t.Context(), "acme", "box"); err != nil || len(all) != 1 || all[0] != row {
		t.Errorf("list: %+v %v, want %+v", all, err, row)
	}
	row.Kind = ""
	if err := c.PutAnchor(t.Context(), "acme", row); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a row with no kind: %v, want ErrRefusedRow", err)
	}
	if _, err := c.Anchors(t.Context(), "tidy", "box"); err == nil {
		t.Error("a fleet the engine does not own answered")
	}
}
