//go:build cgo

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Engine's own code keeps and reads its stop holds and its inbox in the
// fleet's database with no socket to ask: none listens here. A fleet with no
// database holds nobody and has no note, and the Engine's registry, while no
// database of it is open, is unread and never empty (R5).
//
// What it costs when this fails: the Engine asks itself over the door it is
// answering behind, and loses its own data when the door's reads go.
func TestTheEnginesOwnHoldsInboxAndRegistryNeedNoSocket(t *testing.T) { //nolint:paralleltest // it wires the program's holds and registry
	d := foldersIn(t, envIn(t, testkit.ShortDir(t)))
	db, err := databases{dirs: d}.Fleet(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rows := &ownRows{}
	rows.hand(func(_ context.Context, fleet string, write bool) (door.Rows, error) {
		if fleet != "acme" && !write {
			return nil, nil
		}
		return db, nil
	})
	t.Cleanup(spec.RegisterHolds(nil))
	wireHolds(rows, d.State)
	holds, err := spec.WiredHolds(d.State)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)
	if err := holds.PutHolds(t.Context(), []spec.StopHold{{Project: "acme", Agent: "builder-2", By: "hub", Reason: "asleep", At: at}}, true); err != nil {
		t.Fatalf("the hold: %v", err)
	}
	if got, err := holds.Holds(t.Context(), "acme"); err != nil || len(got) != 1 || got[0].Agent != "builder-2" {
		t.Errorf("acme's holds: %+v, %v", got, err)
	}
	if got, err := holds.Holds(t.Context(), "tidy"); err != nil || len(got) != 0 {
		t.Errorf("tidy, which has no database: %+v, %v", got, err)
	}

	notes := answersInbox(rows, d.State, "box")
	if err := notes.Post(t.Context(), paths.Dirs{State: d.State}, "acme", "builder-2", inbox.Note{ID: "n-1", At: at, From: "hub", Text: "B-1 is yours"}); err != nil {
		t.Fatalf("the note: %v", err)
	}
	if got, _, err := notes.Held(d, "acme", "builder-2", 0); err != nil || len(got) != 1 || got[0].Text != "B-1 is yours" {
		t.Errorf("builder-2's notes: %+v, %v", got, err)
	}

	t.Cleanup(spec.RegisterProjectRows(nil))
	wireProjects(d.State)
	registry, err := spec.WiredProjectRows(d.State)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := registry.Projects(t.Context()); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("the registry with no database open: %+v, %v", got, err)
	}
}
