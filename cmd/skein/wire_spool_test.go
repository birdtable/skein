package main

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The binary wires the spool the Orchestrator's round reads, so the round
// reads whether a run that a reboot cut short ended on its own, and the
// write its watch records each notice with: a line appended is read back.
//
// What it costs when this fails: every agent a host reboot killed reads as
// unread, and no plan restarts it; or no notice a round sends is kept,
// so the morning report says none was sent.
func TestTheBinaryWiresTheSpool(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	src, err := spec.WiredEvents(state)
	if err != nil {
		t.Fatalf("the spool is not wired: %v", err)
	}
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	if _, err := src.Between("acme", day, day); err != nil {
		t.Errorf("the wired spool does not read an empty day as an empty one: %v", err)
	}
	at := day.Add(9 * time.Hour)
	if err := spec.SpoolAppend(t.Context(), state, nil, spec.SpoolEvent{TS: at, Project: "acme", Agent: "hub", Kind: spec.SpoolNotified, Src: "reconcile"}); err != nil {
		t.Fatalf("the spool's write is not wired: %v", err)
	}
	if r, err := src.Between("acme", day, at); err != nil || len(r.Of("hub")) != 1 || r.Of("hub")[0].Kind != spec.SpoolNotified {
		t.Errorf("the line appended, read back: %+v %v", r, err)
	}
}
