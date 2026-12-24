package cmd

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Engine's page counts the events that wait and since when the oldest does, and
// says it catches up only while one kept as the Engine was down still waits:
// one that came since is the ordinary work of a running Engine. What was not
// read is never none.
//
// What it costs when this fails: after a downtime a person can't tell whether
// what their agents did meanwhile is lost, or an unread folder reads as clear.
func TestTheEnginesPageSaysWhatWaitsForIt(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 15, 0, 0, time.Local)
	gap := &spec.EngineGap{From: now.Add(-30 * time.Minute), To: now.Add(-4 * time.Minute)}
	for _, c := range []struct {
		waits         eventsWaiting
		gap           *spec.EngineGap
		says, catches string
	}{
		{eventsWaiting{}, gap, "none", ""},
		{eventsWaiting{n: 12, oldest: now.Add(-20 * time.Minute)}, gap, "12, oldest from 11:55", "◐ Catching up: 12 events waiting, the oldest from 11:55. None are lost: they were kept in skein's state folder while it was down."},
		{eventsWaiting{n: 1, oldest: now.Add(-20 * time.Minute)}, gap, "1, from 11:55", "◐ Catching up: 1 event waiting, from 11:55. It isn't lost: it was kept in skein's state folder while it was down."},
		{eventsWaiting{n: 1204, oldest: now.Add(-20 * time.Second)}, nil, "1,204, oldest from 12:14", ""},
		{eventsWaiting{n: 2, oldest: now.Add(-2 * time.Minute)}, gap, "2, oldest from 12:13", ""},
		{eventsWaiting{n: 2, oldest: now.Add(-20 * time.Minute)}, nil, "2, oldest from 11:55", ""},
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

// The page's edge says it catches up while its first line does, and since when
// it runs otherwise.
//
// What it costs when this fails: an Engine still taking in an hour of events
// looks like one that has nothing to do.
func TestTheEnginesPageSaysOnItsEdgeThatItCatchesUp(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 15, 0, 0, time.Local)
	run := spec.EngineOwnRun{StartedAt: now.Add(-4 * time.Minute), Gap: &spec.EngineGap{From: now.Add(-30 * time.Minute), To: now.Add(-4 * time.Minute)}}
	got, err := engine.Look(t.Context(), lookedEngine{run: run}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if edge := enginePage(got, eventsWaiting{n: 3, oldest: now.Add(-20 * time.Minute)}, nil, now).Edge; edge != "catching up" {
		t.Errorf("with events kept as it was down, the edge is %q", edge)
	}
	if edge := enginePage(got, eventsWaiting{}, nil, now).Edge; edge != "up since "+clockWords(run.StartedAt, now) {
		t.Errorf("with none, the edge is %q", edge)
	}
}
