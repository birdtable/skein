package door

import (
	"errors"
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
	s := httptest.NewServer(serving(newInside(k), newCommands(clock), newRouteStats(clock), nil))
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

// A loop that starts again long after the one before it last asked, as one does
// once what that one had begun has ended, has not asked yet: a Command sent
// meanwhile is held for its first ask, and refused once workerGone has passed
// with none.
//
// What it costs when this fails: a person starts an agent as the fleet's loop
// comes back, and is told that the Engine runs no loop for that fleet.
func TestACommandAsALoopStartsAgainIsHeld(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	k := &keeper{owned: []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml", Since: now}}}
	d := &Door{c: newCommands(func() time.Time { return now })}
	now = now.Add(workerGone + time.Minute)
	if _, err := d.c.hold(startCmd("d"), k); !errors.Is(err, spec.ErrEngineNoWorker) {
		t.Fatalf("a Command with no loop asking for %s: %v, want it refused", workerGone+time.Minute, err)
	}
	d.Began("acme")
	if _, err := d.c.hold(startCmd("e"), k); err != nil {
		t.Errorf("a Command as the loop starts again: %v, want it held", err)
	}
	now = now.Add(workerGone + time.Minute)
	if _, err := d.c.hold(startCmd("f"), k); !errors.Is(err, spec.ErrEngineNoWorker) {
		t.Errorf("a Command %s after a start no ask followed: %v, want it refused", workerGone+time.Minute, err)
	}
}
