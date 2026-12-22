package cmd

import (
	"testing"
	"time"

	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/surfaces/tui"
)

// Each of the eleven states stands where a start sees it: the five running
// states are running, an unknown state is unread and never off (R5), and an
// agent at the top has no lead.
//
// What it costs when this fails: the Start screen lists a running agent to
// start again, or an agent whose state was not read as off.
func TestTheStartScreenReadsEachState(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]tui.Status{
		"working": tui.StatusRunning, "waiting on you": tui.StatusRunning, "idle": tui.StatusRunning,
		"starting": tui.StatusRunning, "standing down": tui.StatusRunning,
		"stopped unexpectedly": tui.StatusDown, "exited": tui.StatusOff, "done": tui.StatusOff,
		"not started": tui.StatusOff, "held by you": tui.StatusHeld, "queued": tui.StatusQueued,
		"unknown": tui.StatusUnread, "new to this build": tui.StatusUnread,
	} {
		if got := memberOf(api.Agent{Name: "hub", State: s}).Status; got != want {
			t.Errorf("%q stands as %d, not %d", s, got, want)
		}
	}
	last := time.Date(2026, 12, 15, 10, 2, 0, 0, time.UTC)
	m := memberOf(api.Agent{Name: "hub", ReportsTo: "operator", State: "exited", Desired: "on demand", Last: &api.Doing{Since: last}})
	if m.Lead != "" || m.Status != tui.StatusOff || !m.OnDemand || m.Last == nil || !m.Last.Equal(last) {
		t.Errorf("hub reads as %+v", m)
	}
	if m := memberOf(api.Agent{Name: "builder-2", ReportsTo: "hub", State: "unknown"}); m.Lead != "hub" || m.Status != tui.StatusUnread || m.Last != nil {
		t.Errorf("builder-2 reads as %+v", m)
	}
}
