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
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// leadRound is one round at t0 plus at over a builder whose warning began at
// t0 plus since, or, since under 0, whose context is under it; the result is
// how many notes the inboxes then hold for the lead.
func leadRound(t *testing.T, d Deps, b *inbox, at, since time.Duration, pastLimit bool) int {
	t.Helper()
	a := Agent{Name: "builder-2", Parent: "lead", State: contract.Working}
	if since >= 0 {
		a.ContextPast, a.WarnShare, a.PastShare, a.PastLimit, a.ContextWords = t0.Add(since), 80, true, pastLimit, "context 270,000 of 300,000"
	}
	d.Now = func() time.Time { return t0.Add(at) }
	if _, err := Round(context.Background(), "acme", Assess(a, nil, t0.Add(at), Defaults), d); err != nil {
		t.Fatal(err)
	}
	n := 0
	for i, to := range b.to {
		if to == "lead" && strings.Contains(b.notes[i].Text, "context") {
			n++
		}
	}
	return n
}

// An agent that compacts after its warning costs its lead nothing. One that
// does not, or runs past its limit, costs its lead one note that says what to
// do, and a compaction inside the hour earns no second one.
//
// What it costs when this fails: every near-full context is a turn for its
// lead with nothing to do in it, or a stuck agent is nobody's to see.
func TestALeadHearsOfANearFullContextOnlyWhenItGoesWrong(t *testing.T) {
	t.Parallel()
	setup := func() (Deps, *inbox) {
		b := &inbox{}
		return Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Post: b.post}, b
	}
	m := time.Minute

	d, b := setup()
	for _, r := range []struct{ at, since time.Duration }{{0, 0}, {29 * m, 0}, {31 * m, -1}, {90 * m, -1}} {
		if n := leadRound(t, d, b, r.at, r.since, false); n != 0 {
			t.Fatalf("an agent that compacts: its lead got %d notes: %+v", n, b.notes)
		}
	}
	if !slices.ContainsFunc(b.notes, func(n spec.InboxNote) bool { return strings.HasPrefix(n.Text, "builder-2 "+ContextNear) }) {
		t.Errorf("the agent itself was not told: %+v", b.notes)
	}

	for name, pastLimit := range map[string]bool{"not compacted": false, "past its limit": true} {
		d, b := setup()
		first := 30 * m
		if pastLimit {
			first = m
		}
		leadRound(t, d, b, 0, 0, false)
		if n := leadRound(t, d, b, first, 0, pastLimit); n != 1 {
			t.Fatalf("%s: its lead got %d notes, want 1: %+v", name, n, b.notes)
		}
		said := b.notes[slices.IndexFunc(b.notes, func(n spec.InboxNote) bool { return strings.HasPrefix(n.Text, "builder-2 "+ContextStuck) })].Text
		if !strings.Contains(said, "skein agent stop builder-2 --apply") || strings.Contains(said, "up the ladder") {
			t.Errorf("%s: the lead's note does not say what to do: %q", name, said)
		}
		leadRound(t, d, b, first+m, -1, false) // it compacts
		if n := leadRound(t, d, b, first+40*m, first+2*m, true); n != 1 {
			t.Errorf("%s: a second climb inside the hour: %d notes to the lead, want 1", name, n)
		}
		leadRound(t, d, b, first+61*m, -1, false)
		if n := leadRound(t, d, b, first+120*m, first+62*m, false); n != 2 {
			t.Errorf("%s: a climb gone wrong after the hour: %d notes to the lead, want 2", name, n)
		}
	}
}
