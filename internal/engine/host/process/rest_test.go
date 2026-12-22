package process

import (
	"context"
	"testing"
	"time"
)

// The engine rests once nothing has held it up for one whole grace, and
// never sooner: a reason that comes and goes starts the grace again, and a
// reason that stays keeps it up however long.
//
// What it costs when this fails: the engine stops under a running agent or
// a start that waits, whose restart then never comes, or it never stops and
// a machine with no agent keeps a program running.
func TestTheEngineRestsAfterOneWholeGraceWithNoReason(t *testing.T) {
	t.Parallel()
	const grace = 5 * time.Minute
	start := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		why  map[int]string // the reason read at each minute, "" for none
		all  string         // the reason at every other minute
		want int            // the minute it rests at, -1 for never
	}{
		{name: "nothing holds it", want: 5},
		{name: "a session runs all along", all: "acme's hub runs", want: -1},
		{name: "a session ends at 7", why: map[int]string{0: "r", 1: "r", 2: "r", 3: "r", 4: "r", 5: "r", 6: "r"}, want: 12},
		{name: "a command comes in the last minute", why: map[int]string{4: "a command is connected"}, want: 10},
	} {
		r := resting{grace: grace}
		got := -1
		for m := range 30 {
			why := c.all
			if w, ok := c.why[m]; ok {
				why = w
			}
			if r.rests(start.Add(time.Duration(m)*time.Minute), why) {
				got = m
				break
			}
		}
		if got != c.want {
			t.Errorf("%s: rests at minute %d, want %d", c.name, got, c.want)
		}
	}
}

// Each source is asked until one names a reason, and one that can't be read
// is a reason, saying so.
//
// What it costs when this fails: a database that can't be read for a moment
// stops the engine while an agent of that fleet runs.
func TestAnUnreadSourceKeepsTheEngineUp(t *testing.T) {
	t.Parallel()
	none := func(context.Context) (string, error) { return "", nil }
	unread := func(context.Context) (string, error) { return "", context.DeadlineExceeded }
	runs := func(context.Context) (string, error) { return "acme's hub runs", nil }
	for _, c := range []struct {
		name string
		from []reasonToStay
		want string
	}{
		{"none", []reasonToStay{none, none}, ""},
		{"one runs", []reasonToStay{none, runs}, "acme's hub runs"},
		{"one is unread", []reasonToStay{none, unread}, "what needs the Engine could not be read: context deadline exceeded"},
	} {
		if got := heldUp(t.Context(), c.from); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
