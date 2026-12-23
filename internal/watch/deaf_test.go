package watch

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// deafs is the findings among a's that say its session takes no notes.
func deafs(a Agent, events []spec.SpoolEvent, now time.Time) []Finding {
	return slices.DeleteFunc(Assess(a, events, now, Defaults), func(f Finding) bool { return f.Kind != Deaf })
}

// A session whose SessionStart answer was lost watches no file: a note sent
// to it is reported by no hook while it works. Its lead is told a minute
// after the note was written, by the round its own clock asks for, with what
// to do; once a start, though the note is taken at the turn's end and
// another then waits; and again after the next start, if that one is deaf too.
//
// What it costs when this fails: an agent works for an hour past the order
// that told it to stop, and its lead sees only "not read yet".
func TestALeadIsToldWithinAMinuteOfASessionThatTakesNoNotes(t *testing.T) {
	t.Parallel()
	// The start is recorded before the answer is written, so it has its row.
	events := []spec.SpoolEvent{ev(0, spec.SpoolSessionStart, nil), ev(1, spec.SpoolTurnStart, nil), ev(2, spec.SpoolToolBefore, nil)}
	sent := t0.Add(3 * time.Minute)
	a := builder
	a.State, a.Held, a.HeldSince = contract.Working, 1, sent

	if f := deafs(a, events, sent.Add(59*time.Second)); len(f) != 0 {
		t.Errorf("before a minute: %+v, want none", f)
	}
	due := sent.Add(time.Minute)
	if !slices.ContainsFunc(Clocks(a, events, sent, Defaults), func(c spec.Clocked) bool { return c.At.Equal(due) }) {
		t.Errorf("no clock comes due at %s, a minute after the note: %+v", due, Clocks(a, events, sent, Defaults))
	}
	found := deafs(a, events, due)
	if len(found) != 1 || found[0].Lead != "shop-lead" {
		t.Fatalf("a minute after the note: %+v, want one finding for shop-lead", found)
	}
	for _, want := range []string{"1 note", "when its turn ends", "skein agent pause builder-2", "skein agent start builder-2"} {
		if !strings.Contains(found[0].Line(due), want) {
			t.Errorf("the line does not say %q: %s", want, found[0].Line(due))
		}
	}

	now := due
	posted := map[string]int{}
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: t.TempDir()}, Now: func() time.Time { return now },
		Post: func(_ context.Context, _ paths.Dirs, _, to string, _ spec.InboxNote) error { posted[to]++; return nil }}
	round := func(at time.Time, a Agent, events []spec.SpoolEvent) {
		t.Helper()
		now = at
		if _, err := Round(t.Context(), "acme", deafs(a, events, at), d); err != nil {
			t.Fatal(err)
		}
	}
	round(due, a, events)
	taken := a
	taken.Held, taken.HeldSince = 0, time.Time{}
	round(due.Add(time.Minute), taken, events) // the turn ended, and Stop gave it the note
	a.HeldSince = due.Add(5 * time.Minute)
	round(a.HeldSince.Add(2*time.Minute), a, events)
	if posted["shop-lead"] != 1 || len(posted) != 1 {
		t.Errorf("told %v over one start, want shop-lead once", posted)
	}

	events = append(events, ev(20, spec.SpoolSessionStart, nil), ev(21, spec.SpoolTurnStart, nil))
	a.HeldSince = t0.Add(22 * time.Minute)
	round(t0.Add(24*time.Minute), a, events)
	if posted["shop-lead"] != 2 {
		t.Errorf("told %v after a second start that is deaf too, want shop-lead twice", posted)
	}
}

// Nothing is said of a session whose hook reported a file since its start,
// whether or not it took the note (a focus withholds one); of one whose
// events were not read (R5); of a note written before the start until the
// session has had its minute; of an agent that is down; or of a session
// older than the events a round reads, whose reports may be past them.
//
// What it costs when this fails: a lead is told to pause and start an agent
// that is well, and learns to skim the notice that names a real one.
func TestASessionThatMayTakeItsNotesIsNotCalledDeaf(t *testing.T) {
	t.Parallel()
	start := ev(0, spec.SpoolSessionStart, nil)
	base := builder
	base.State, base.Held, base.HeldSince = contract.Working, 1, t0.Add(10*time.Minute)
	with := func(set func(*Agent)) Agent { a := base; set(&a); return a }
	other := ev(5, spec.SpoolNative, nil)
	other.Session = "s0"
	for name, c := range map[string]struct {
		a      Agent
		events []spec.SpoolEvent
		at     time.Time
		deaf   bool
	}{
		"the control":                       {base, []spec.SpoolEvent{start}, t0.Add(12 * time.Minute), true},
		"another session's report":          {base, []spec.SpoolEvent{start, other}, t0.Add(12 * time.Minute), true},
		"reported a file":                   {base, []spec.SpoolEvent{start, ev(5, spec.SpoolNative, nil)}, t0.Add(12 * time.Minute), false},
		"events unread":                     {with(func(a *Agent) { a.EventsUnread = true }), []spec.SpoolEvent{start}, t0.Add(12 * time.Minute), false},
		"no note":                           {with(func(a *Agent) { a.Held = 0 }), []spec.SpoolEvent{start}, t0.Add(12 * time.Minute), false},
		"down":                              {with(func(a *Agent) { a.State = contract.Exited }), []spec.SpoolEvent{start}, t0.Add(12 * time.Minute), false},
		"held before the start, 30 s in":    {with(func(a *Agent) { a.HeldSince = t0.Add(-time.Hour) }), []spec.SpoolEvent{start}, t0.Add(30 * time.Second), false},
		"held before the start, a minute":   {with(func(a *Agent) { a.HeldSince = t0.Add(-time.Hour) }), []spec.SpoolEvent{start}, t0.Add(time.Minute), true},
		"no row of its own":                 {base, nil, t0.Add(12 * time.Minute), false},
		"older than the events a round has": {with(func(a *Agent) { a.HeldSince = t0.Add(24 * time.Hour) }), []spec.SpoolEvent{start}, t0.Add(25 * time.Hour), false},
	} {
		if got := deafs(c.a, c.events, c.at); (len(got) == 1) != c.deaf {
			t.Errorf("%s: %+v, want deaf %t", name, got, c.deaf)
		}
	}
}
