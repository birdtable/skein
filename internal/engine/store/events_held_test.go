//go:build cgo

package store

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EventsHeld counts a fleet's rows of the window up to a cursor, its own
// row among them, in the order EventPage pages them: what a reader that
// read up to the cursor holds.
//
// What it costs when this fails: a round's kept read takes a count that is
// not its own rows', and keeps a deleted row or misses a late one.
func TestEventsHeldCountsTheWindowUpToTheCursor(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	sqlExec(t, w, `INSERT INTO events (id, "at", project, kind, src) VALUES
		('a', TIMESTAMPTZ '2026-12-10 10:00:00+00', 'acme', 'k', 'skein'),
		('b', TIMESTAMPTZ '2026-12-10 11:00:00+00', 'acme', 'k', 'skein'),
		('c', TIMESTAMPTZ '2026-12-10 11:00:00+00', 'acme', 'k', 'skein'),
		('d', TIMESTAMPTZ '2026-12-10 12:00:00+00', 'acme', 'k', 'skein'),
		('e', TIMESTAMPTZ '2026-12-10 11:00:00+00', 'acme', 'other', 'skein'),
		('f', TIMESTAMPTZ '2026-12-10 11:00:00+00', 'shop', 'k', 'skein')`)
	at := func(h int) time.Time { return time.Date(2026, 12, 10, h, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		kind  string
		from  time.Time
		after spec.EventCursor
		want  int
	}{
		{"k", at(9), spec.EventCursor{At: at(11), ID: "b"}, 2},
		{"k", at(9), spec.EventCursor{At: at(11), ID: "c"}, 3},
		{"k", at(11), spec.EventCursor{At: at(11), ID: "c"}, 2},
		{"", at(9), spec.EventCursor{At: at(11), ID: "c"}, 3}, // e sorts after c at 11:00
		{"k", at(9), spec.EventCursor{At: at(13), ID: ""}, 4},
	} {
		n, err := w.EventsHeld(t.Context(), "acme", c.kind, c.from, at(23), c.after)
		if err != nil || n != c.want {
			t.Errorf("kind %q from %v to %v: %d rows (%v), want %d", c.kind, c.from, c.after, n, err, c.want)
		}
	}
}
