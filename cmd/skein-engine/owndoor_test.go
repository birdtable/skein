package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ownDoor is a door's keeper of fleets with no database, owning acme, unable
// to own tidy, and with one commit to follow.
type ownDoor struct{ door.Keeper }

func (ownDoor) Ledger(context.Context, string, bool) (door.Rows, error) { return nil, nil }

func (ownDoor) Owned() []spec.EngineFleet { return []spec.EngineFleet{{Name: "acme"}} }

func (ownDoor) Refused() map[string]string { return map[string]string{"tidy": "its file is gone"} }

func (ownDoor) Follow(_ context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) { //nolint:unparam // spec.EngineStream's signature
	moved := make(chan spec.Moved, 1)
	moved <- spec.Moved{Project: "acme", Cursor: after}
	return moved, nil
}

// The Engine keeps and reads its fleets' readings, and holds and nudges a read
// for a note, in its own process: its door is open and never served, so a
// call over the socket would not answer. Before the door is handed over, each
// is unread and never empty (R5).
//
// What it costs when this fails: a loop asks its own Engine over its socket,
// which loses these once its read routes are gone.
func TestTheEnginesOwnReadingsAndWaitsNeedNoSocket(t *testing.T) { //nolint:paralleltest // serial: it sets the process's wiring
	state := testkit.ShortDir(t)
	rows := &ownRows{}
	t.Cleanup(wireReadings(rows, state))
	notes := &ownInbox{rows: rows}
	if _, err := cmd.EngineReadings(state).Reading(t.Context(), "acme"); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a reading before the door is open: %v, want the engine not up", err)
	}
	if _, err := notes.NoteWithin(t.Context(), "acme", "box", "builder-2", 0, time.Millisecond); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a wait before the door is open: %v, want the engine not up", err)
	}

	d, err := door.Open(t.Context(), state, ownDoor{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	rows.handInside(d.Inside())
	at := time.Now().UTC()
	if err := cmd.EngineReadings(state).PutReading(t.Context(), spec.EngineReadingPut{Project: "acme", At: at, Report: []byte(`{}`)}); err != nil {
		t.Fatalf("the put: %v", err)
	}
	read, err := spec.WiredReadings(state)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := read.Reading(t.Context(), "acme"); err != nil || got.None || !got.At.Equal(at) {
		t.Errorf("acme's reading: %+v, %v", got, err)
	}
	if got, err := notes.NoteWithin(t.Context(), "acme", "box", "builder-2", 0, time.Millisecond); err != nil || len(got) != 0 {
		t.Errorf("a wait in a fleet with no database: %+v, %v", got, err)
	}
	if got, err := notes.HeldNotesWithin(t.Context(), "acme", "box", "builder-2", time.Millisecond); err != nil || len(got) != 0 {
		t.Errorf("the held read: %+v, %v", got, err)
	}
	if err := notes.NudgeNotes(t.Context(), "acme", "box", "builder-2", at); err != nil {
		t.Errorf("the nudge: %v", err)
	}
}

// The Engine answers its own loops that it is up, what fleets it owns and what
// they commit, in its own process: its door is open and never served. Before
// the door is handed over, each is unread and never empty (R5).
//
// What it costs when this fails: a loop asks its own Engine over its socket,
// which loses these once its read routes are gone.
func TestTheEnginesOwnFleetsAndStreamNeedNoSocket(t *testing.T) { //nolint:paralleltest // serial: it sets the process's wiring
	state := testkit.ShortDir(t)
	rows := &ownRows{}
	t.Cleanup(wireDoor(rows, state))
	if err := cmd.EngineDoor(state).Up(t.Context()); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("up before the door is open: %v, want the engine not up", err)
	}
	if _, err := cmd.EngineDoor(state).Fleets(t.Context()); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("the fleets before the door is open: %v, want the engine not up", err)
	}
	if _, err := cmd.EngineStream(state).Follow(t.Context(), spec.StreamCursor{}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("the stream before the door is open: %v, want the engine not up", err)
	}

	d, err := door.Open(t.Context(), state, ownDoor{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	rows.handInside(d.Inside())
	if err := cmd.EngineDoor(state).Up(t.Context()); err != nil {
		t.Errorf("up: %v", err)
	}
	got, err := cmd.EngineDoor(state).Fleets(t.Context())
	if err != nil || got.Contract != spec.DoorVersion || len(got.Fleets) != 1 || got.Fleets[0].Name != "acme" || got.Refused["tidy"] == "" {
		t.Errorf("the fleets: %+v, %v; want acme owned and tidy refused", got, err)
	}
	moved, err := cmd.EngineStream(state).Follow(t.Context(), spec.StreamCursor{Run: "r", Seq: 3})
	if err != nil {
		t.Fatal(err)
	}
	if m := <-moved; m.Project != "acme" || m.Cursor.Seq != 3 {
		t.Errorf("the commit followed: %+v", m)
	}
}
