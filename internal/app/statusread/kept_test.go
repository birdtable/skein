package statusread

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// heldRows is an Engine's event table: the rows of a window oldest first,
// as the store orders them, those past a cursor, and the count up to it.
// Reads counts each kind of read; failAfter makes the next read past a
// cursor fail; uncounted answers no count, as an older Engine does.
type heldRows struct {
	spec.EngineReads
	rows                 *[]spec.SpoolEvent
	full, after          *int
	failAfter, uncounted *bool
}

func (h heldRows) window(from, to time.Time) []spec.SpoolEvent {
	var out []spec.SpoolEvent
	for _, e := range *h.rows {
		if !e.TS.Before(from) && !e.TS.After(to) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b spec.SpoolEvent) int { return cmp.Or(a.TS.Compare(b.TS), cmp.Compare(a.ID, b.ID)) })
	return out
}

func (h heldRows) EventsOfKind(_ context.Context, _, _ string, from, to time.Time) ([]spec.SpoolEvent, error) {
	*h.full++
	return h.window(from, to), nil
}

func (h heldRows) EventsAfter(_ context.Context, _, _ string, from, to time.Time, c spec.EventCursor) ([]spec.SpoolEvent, int, bool, error) {
	*h.after++
	if *h.failAfter {
		*h.failAfter = false
		return nil, 0, false, spec.ErrEngineDown
	}
	var past []spec.SpoolEvent
	n := 0
	for _, e := range h.window(from, to) {
		if e.TS.After(c.At) || e.TS.Equal(c.At) && e.ID > c.ID {
			past = append(past, e)
		} else {
			n++
		}
	}
	return past, n, !*h.uncounted, nil
}

func keptIDs(r spec.SpoolRead) string {
	var out []string
	for _, e := range r.Events {
		out = append(out, e.ID)
	}
	return strings.Join(out, " ")
}

// A round's kept read answers what a full read of the same window answers,
// round after round: as rows land, as rows pass the 24 h edge, when a row
// lands behind the last one kept or one is deleted (the count differs, and
// every row is read again), with an Engine that answers no count, and for a
// new reader, whose first read is a full one. A read that fails is unread
// and the next round is whole again.
//
// What it costs when this fails: the worker judges a fleet on rows that
// differ from the Engine's, missing a late refusal or keeping a deleted one;
// or every round reads 24 h of rows again, about 13 MB, as it did.
func TestAKeptReadAnswersWhatAFullReadAnswers(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var rows []spec.SpoolEvent
	add := func(id string, at time.Time) { rows = append(rows, spec.SpoolEvent{ID: id, TS: at}) }
	for i := range 48 {
		add("r"+string(rune('A'+i%26))+string(rune('a'+i/26)), t0.Add(-time.Duration(i)*30*time.Minute))
	}
	full, after := 0, 0
	failAfter, uncounted := false, false
	h := heldRows{rows: &rows, full: &full, after: &after, failAfter: &failAfter, uncounted: &uncounted}
	ev := Events{List: onList, Reads: func(string) spec.EngineReads { return h }}
	k := &KeptEvents{Events: ev}
	now := t0
	round := func(name string, wantFull bool) {
		t.Helper()
		before := full
		got, err := k.Between("acme", now.Add(-24*time.Hour), now)
		if err != nil {
			t.Fatal(err)
		}
		fullReads := full - before
		want, _ := ev.Between("acme", now.Add(-24*time.Hour), now)
		full--
		if keptIDs(got) != keptIDs(want) || len(got.Unread) != 0 {
			t.Errorf("%s: the kept read is %q (unread %v), a full read %q", name, keptIDs(got), got.Unread, keptIDs(want))
		}
		if (fullReads > 0) != wantFull {
			t.Errorf("%s: %d full reads, want a full read %v", name, fullReads, wantFull)
		}
	}
	round("a first read", true)
	now = now.Add(time.Minute)
	add("new1", now.Add(-10*time.Second))
	add("new2", now)
	round("rows that landed", false)
	now = now.Add(2 * time.Hour)
	round("rows past the 24 h edge", false)
	add("late", now.Add(-3*time.Hour))
	round("a row that landed behind the last one", true)
	rows = slices.DeleteFunc(rows, func(e spec.SpoolEvent) bool { return e.ID == "new2" })
	now = now.Add(time.Minute)
	round("a row deleted", true)
	uncounted = true
	round("an Engine that answers no count", true)
	uncounted = false
	failAfter = true
	add("while down", now)
	if got, _ := k.Between("acme", now.Add(-24*time.Hour), now); len(got.Unread) == 0 || len(got.Events) != 0 {
		t.Errorf("a read that failed: %+v, want it unread and no rows", got)
	}
	round("the round after a failed read", false)
	k = &KeptEvents{Events: ev}
	round("a new reader, as after a restart", true)
	if after == 0 {
		t.Error("no read past a cursor was asked")
	}
}

// A read of an Engine whose reads take no cursor is every row each time.
func TestAKeptReadOfReadsWithNoCursorIsAFullRead(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	r := eventRows{rows: []spec.SpoolEvent{{ID: "a", TS: at}}}
	k := &KeptEvents{List: onList, Reads: func(string) spec.EngineReads { return r }}
	for range 2 {
		got, err := k.Between("acme", at.Add(-time.Hour), at.Add(time.Hour))
		if err != nil || keptIDs(got) != "a" {
			t.Fatalf("got %q, %v", keptIDs(got), err)
		}
	}
	if _, err := (&KeptEvents{}).Between("acme", at, at); err == nil {
		t.Error("a KeptEvents with no reads read something")
	}
}
