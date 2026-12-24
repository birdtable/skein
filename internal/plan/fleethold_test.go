package plan_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec/holdfake"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's stop keeps when and why an agent was off already, and says who
// stood down the ones it ended.
//
// What it costs when this fails: after a fleet is stood down nobody can tell
// which agents had finished and which were interrupted, so nobody knows
// which to bring back.
func TestAFleetStopKeepsWhenAndWhyAnAgentWasOff(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	holdfake.Wire(t, state)
	h := plan.HoldsAt(state, "acme")
	ctx := context.Background()
	then, now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC), time.Date(2026, 12, 23, 10, 8, 0, 0, time.UTC)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(h.HoldAsleep(ctx, "asleep", then))
	must(h.HoldParked(ctx, "parked", "hub", "", then))
	must(h.HoldStopped(ctx, []string{"stopped"}, "stop", then))
	off := map[string]bool{"asleep": true, "parked": true, "stopped": true, "fell": true}
	all := []string{"asleep", "parked", "stopped", "fell", "running"}
	for range 2 { // a second fleet stop changes nothing of them either
		must(h.HoldFleet(ctx, all, func(a string) bool { return off[a] }, "stop --all", "lead", now))
		off["running"] = true
	}
	got, err := h.ReadStopped()
	must(err)
	for name, want := range map[string]struct {
		at   time.Time
		says string
	}{
		"asleep":  {then, "stood down idle at 22 Dec 06:00Z"},
		"parked":  {then, "paused at 22 Dec 06:00Z"},
		"stopped": {then, "at 06:00Z"},
		"fell":    {now, "already off"},
		"running": {now, "the fleet was stood down by lead"},
	} {
		s := got[name]
		if said := plan.HoldNote(s, name); !s.At.Equal(want.at) || s.Reason != "" || !strings.Contains(said, want.says) {
			t.Errorf("%s: at %s, reason %q, said %q; want at %s and %q", name, s.At, s.Reason, said, want.at, want.says)
		}
	}
	if said := plan.HoldNote(got["stopped"], "stopped"); strings.Contains(said, "stop --all") {
		t.Errorf("an earlier stop's hold was written over: %q", said)
	}
}
