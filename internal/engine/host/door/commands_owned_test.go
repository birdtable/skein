package door

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet handed over just now has its worker on the way: a Command before
// that worker's first ask is held for it, as one after an ask is, until
// workerGone has passed since the fleet was owned with no ask.
//
// What it costs when this fails: a command hands the Engine a fleet, the
// next command for it a second later is refused as having no worker, and
// a person's park or stop after a start ends exit 4 with nothing done.
func TestAFleetJustHandedOverTakesACommandBeforeItsWorkerAsks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC)
	k := &keeper{owned: []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml", Since: now}}}
	mux := http.NewServeMux()
	commandRoutes(mux, k, newCommands(func() time.Time { return now }))
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	now = now.Add(time.Second)
	var q spec.EngineQueued
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), &q); got != http.StatusOK || q.ID == "" {
		t.Errorf("a Command a second after the fleet was owned, before its worker asked: %d %+v, want it taken", got, q)
	}
	now = now.Add(workerGone + time.Second)
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), nil); got != http.StatusConflict {
		t.Errorf("a Command %s after the fleet was owned, its worker never asking: %d, want 409", workerGone, got)
	}
}

// A Command taken while its fleet was on call, and still waiting when the
// fleet is owned, goes to the owned fleet's worker: owning the fleet ends
// the worker on call, which would never take it. A fleet not owned keeps
// its worker on call's Commands to that worker alone.
//
// What it costs when this fails: two sends at once to a fleet the Engine
// keeps none of hand it over between them, and the second waits its whole
// bound, five minutes, for a worker that is gone, then ends refused.
func TestACommandWaitingOnCallGoesToTheWorkerOfTheFleetOwnedSince(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 12, 23, 0, 0, 0, time.UTC)
	k := &keeper{}
	mux := http.NewServeMux()
	commandRoutes(mux, k, newCommands(func() time.Time { return now }))
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	var q spec.EngineQueued
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), &q); got != http.StatusOK || q.ID == "" {
		t.Fatalf("a Command for a fleet not owned: %d %+v, want it taken, on call", got, q)
	}
	if got := served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil); got != http.StatusNoContent {
		t.Errorf("acme's own worker asked while acme is on call, not owned: %d, want 204", got)
	}
	k.owned = []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml", Since: now}}
	var cmd spec.EngineCommand
	if got := served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, &cmd); got != http.StatusOK || cmd.ID != q.ID {
		t.Errorf("the owned fleet's worker asked: %d %+v, want the Command taken on call, %s", got, cmd, q.ID)
	}
}
