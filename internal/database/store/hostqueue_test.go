//go:build cgo

package store

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A start the Host holds is one row: held again it takes the new reason and
// keeps its turn, the rows read back by machine the oldest first, and a row
// that is dropped is gone, one not there dropping with no error. The rows
// are still there when the database is opened again.
//
// What it costs when this fails: a start loses its turn each time its
// reason moves, or a restart forgets who waits.
func TestAHeldStartKeepsItsTurnAndOutlivesTheWriter(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dirs := paths.Dirs{State: isolate.TempDir(t)}
	w, err := OpenFleetWriter(ctx, dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	first := spec.HostQueued{Project: "acme", Machine: "box", Agent: "hub", WaitsFor: spec.WaitsForPlace, Reason: "4 of 4 run", Since: at}
	for _, q := range []spec.HostQueued{
		{Project: "acme", Machine: "box", Agent: "builder-2", WaitsFor: spec.WaitsForLogin, Reason: "no login", Since: at.Add(time.Minute)},
		first,
		{Project: "acme", Machine: "other", Agent: "lead", WaitsFor: spec.WaitsForPlace, Reason: "full", Since: at},
	} {
		if err := w.HoldStart(ctx, q); err != nil {
			t.Fatalf("hold %+v: %v", q, err)
		}
	}
	first.WaitsFor, first.Reason = spec.WaitsForMemory, "1 GB free"
	again := first
	again.Since = at.Add(time.Hour)
	if err := w.HoldStart(ctx, again); err != nil {
		t.Fatal(err)
	}
	if err := w.HoldStart(ctx, spec.HostQueued{Project: "acme", Machine: "box", Agent: "x", WaitsFor: "luck", Reason: "r", Since: at}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a start waiting for luck was taken: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	w, err = OpenFleetWriter(ctx, dirs, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })

	got, err := w.HeldStarts(ctx, "acme", "box")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != first || got[1].Agent != "builder-2" {
		t.Fatalf("held on box: %+v, want %+v then builder-2", got, first)
	}
	for range 2 {
		if err := w.DropStart(ctx, "acme", "box", "hub"); err != nil {
			t.Fatal(err)
		}
	}
	if got, err = w.HeldStarts(ctx, "acme", "box"); err != nil || len(got) != 1 {
		t.Fatalf("after the drop: %+v, %v", got, err)
	}
}
