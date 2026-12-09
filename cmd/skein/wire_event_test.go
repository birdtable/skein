package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The binary wires the event source the Orchestrator's round reads, which
// reads skein-engine's rows alone, and the write its watch records each
// notice with: for a fleet with a database and no Engine running, a line
// appended is not read back, and the read says it is unread.
//
// What it costs when this fails: a round takes an event no Engine holds for what the
// Engine holds, or a stopped Engine reads as a fleet where nothing happened.
func TestTheBinaryWiresTheEvents(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	db, err := paths.Dirs{State: state}.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.MkdirAll(filepath.Dir(db), 0o700), os.WriteFile(db, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	src, err := spec.WiredEvents(state)
	if err != nil {
		t.Fatalf("the events' source is not wired: %v", err)
	}
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	at := day.Add(9 * time.Hour)
	if err := spec.SpoolAppend(t.Context(), state, nil, spec.SpoolEvent{TS: at, Project: "acme", Agent: "hub", Kind: spec.SpoolNotified, Src: "reconcile"}); err != nil {
		t.Fatalf("the events' send is not wired: %v", err)
	}
	if r, err := src.Between("acme", day, at); err == nil && (len(r.Events) != 0 || len(r.Unread) == 0) {
		t.Errorf("with no Engine, the read is %+v, want nothing read and said unread", r)
	}
}
