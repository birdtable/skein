package door

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An engine that just started owns the fleets on its list, and no loop of theirs has
// asked yet: a Command is held for the first ask, which takes it. A loop that has still
// not asked workerGone after the fleet was taken is refused, saying it never did.
//
// What it costs when this fails: the first command after the Engine starts is told that
// the fleet has no loop and nothing was done, while the loop is starting.
func TestACommandBeforeTheLoopsFirstAskIsHeldForIt(t *testing.T) {
	t.Parallel()
	taken := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	now := taken.Add(time.Second)
	clock := func() time.Time { return now }
	k := &keeper{owned: []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml", Since: taken}}}
	s := httptest.NewServer(serving(newInside(k), newCommands(clock), newRouteStats(clock), nil))
	t.Cleanup(s.Close)

	var q spec.EngineQueued
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), &q); got != http.StatusOK || q.ID == "" {
		t.Fatalf("a Command before the loop's first ask: %d %+v, want it held", got, q)
	}
	var c spec.EngineCommand
	if got := served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, &c); got != http.StatusOK || c.ID != q.ID {
		t.Errorf("the loop's first ask: %d %+v, want the Command %s", got, c, q.ID)
	}

	now = taken.Add(workerGone + time.Second)
	if _, err := newCommands(clock).hold(startCmd("d"), k); !errors.Is(err, spec.ErrEngineNoWorker) || !strings.Contains(err.Error(), "no loop for acme has asked yet") {
		t.Errorf("a Command %s after the fleet was taken, no loop having asked: %v, want it refused, saying none has yet", workerGone, err)
	}
}
