package door

import (
	"net/http"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A worker that took a Command and has not answered it is at work, not
// gone: it asks for the next only once it has answered this one, which at
// the machine's cap takes minutes. Past workerGone with its Command in
// hand a Command is still held for it, and once it has answered and asked
// no more, it is gone as before.
//
// What it costs when this fails: a command is refused "no worker has asked
// since 1m15s" while the worker is applying another, and the person is
// told to run what the worker would have.
func TestAWorkerAtWorkOnACommandIsNotGone(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	s := commandDoor(t, &now)
	served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil) // the worker has asked
	var q spec.EngineQueued
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), &q); got != http.StatusOK {
		t.Fatalf("the Command: %d", got)
	}
	var taken spec.EngineCommand
	if got := served(t, s, http.MethodGet, PendingPath+"?fleet=acme&wait=1s", nil, &taken); got != http.StatusOK || taken.ID != q.ID {
		t.Fatalf("the worker's take: %d %+v", got, taken)
	}
	now = now.Add(workerGone + time.Minute)
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("e"), nil); got != http.StatusOK {
		t.Errorf("a Command while the worker applies one for %s: %d, want it held", workerGone+time.Minute, got)
	}
	if got := served(t, s, http.MethodPost, AppliedPath, spec.EngineApplied{Contract: spec.DoorVersion, ID: q.ID}, nil); got != http.StatusOK {
		t.Fatalf("the worker's answer: %d", got)
	}
	now = now.Add(workerGone + time.Minute)
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("f"), nil); got != http.StatusConflict {
		t.Errorf("a Command after the worker answered and asked no more: %d, want 409", got)
	}
}
