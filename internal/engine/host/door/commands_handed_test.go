package door

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A fleet handed over again is given its loop again, which has not asked yet:
// how long ago the last one asked says nothing of it, so a Command right
// after is held for it.
//
// What it costs when this fails: a fleet's start starts its stopped loop, and
// the person is told that nothing was done.
func TestACommandRightAfterAHandOverIsHeld(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	k := &keeper{owned: []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml"}}}
	s := httptest.NewServer(serving(k, newCommands(clock), newRouteStats(clock), nil))
	t.Cleanup(s.Close)
	served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil) // the loop has asked
	now = now.Add(workerGone + time.Minute)
	own := spec.EngineOwn{Contract: spec.DoorVersion, Name: "acme", File: "/box/acme/skein.toml"}
	if got := served(t, s, http.MethodPost, OwnPath, own, nil); got != http.StatusOK {
		t.Fatalf("the hand-over: %d", got)
	}
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), nil); got != http.StatusOK {
		t.Errorf("a Command right after the hand-over: %d, want it held", got)
	}
	now = now.Add(workerGone + time.Minute)
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("e"), nil); got != http.StatusConflict {
		t.Errorf("a Command %s after a hand-over no loop asked after: %d, want 409", workerGone+time.Minute, got)
	}
}
