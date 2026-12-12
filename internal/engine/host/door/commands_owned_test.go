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
