package main

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The binary wires the spool the Orchestrator's round reads, so the round
// reads whether a run that a reboot cut short ended on its own.
//
// What it costs when this fails: every agent a host reboot killed reads as
// unread, and no plan restarts it.
func TestTheBinaryWiresTheSpool(t *testing.T) {
	t.Parallel()
	src, err := spec.WiredEvents(isolate.TempDir(t))
	if err != nil {
		t.Fatalf("the spool is not wired: %v", err)
	}
	day := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	if _, err := src.Between("acme", day, day); err != nil {
		t.Errorf("the wired spool does not read an empty day as an empty one: %v", err)
	}
}
