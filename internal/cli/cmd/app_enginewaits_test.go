package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Engine's page counts the events that wait and how old the oldest is, and
// says it catches up only while one kept as the Engine was down still waits:
// one that came since is the ordinary work of a running Engine. What was not
// read is never none.
//
// What it costs when this fails: after a downtime a person can't tell whether
// what their agents did meanwhile is lost, or an unread folder reads as clear.
func TestTheEnginesPageSaysWhatWaitsForIt(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 15, 0, 0, time.UTC)
	gap := &spec.EngineGap{From: now.Add(-30 * time.Minute), To: now.Add(-4 * time.Minute)}
	for _, c := range []struct {
		waits         eventsWaiting
		gap           *spec.EngineGap
		says, catches string
	}{
		{eventsWaiting{}, gap, "none", ""},
		{eventsWaiting{n: 12, oldest: now.Add(-20 * time.Minute)}, gap, "12, the oldest 20 min", "Catching up after 26 min down: 12 events wait, the oldest 20 min. None is lost."},
		{eventsWaiting{n: 1, oldest: now.Add(-20 * time.Minute)}, gap, "1, the oldest 20 min", "Catching up after 26 min down: 1 event waits, the oldest 20 min. None is lost."},
		{eventsWaiting{n: 2, oldest: now.Add(-2 * time.Minute)}, gap, "2, the oldest 2 min", ""},
		{eventsWaiting{n: 2, oldest: now.Add(-20 * time.Minute)}, nil, "2, the oldest 20 min", ""},
		{eventsWaiting{n: 1, unread: "access is denied"}, gap, "unread: access is denied", ""},
	} {
		if got := c.waits.says(now); got != c.says {
			t.Errorf("%+v says %q, not %q", c.waits, got, c.says)
		}
		if got := c.waits.catchingUp(spec.EngineOwnRun{Gap: c.gap}, now); got != c.catches {
			t.Errorf("%+v catches up as %q, not %q", c.waits, got, c.catches)
		}
	}
}
