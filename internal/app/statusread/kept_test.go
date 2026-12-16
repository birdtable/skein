package statusread

import (
	"cmp"
	"context"
	"reflect"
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

// splitIDs is each agent's row ids in a split, in its order.
func splitIDs(by map[string][]spec.SpoolEvent) map[string]string {
	out := map[string]string{}
	for agent, rows := range by {
		var ids []string
		for _, e := range rows {
			ids = append(ids, e.ID)
		}
		out[agent] = strings.Join(ids, " ")
	}
	return out
}

// A round's kept read answers what a full read of the same window, split by
// agent, answers, round after round: as rows land, as rows pass the 24 h
// edge, as every row of one agent passes it, when a row
// lands behind the last one kept or one is deleted (the count differs, and
// every row is read again), with an Engine that answers no count, and for a
// new reader, whose first read is a full one. A read that fails is unread
// and the next round is whole again.
//
// What it costs when this fails: the worker judges a fleet on rows that
// differ from the Engine's, or that are not the agent's own, missing a late
// refusal, a recorded question or a stall, or keeping a deleted one; or every
// round reads 24 h of rows again, about 13 MB, as it did.
func TestAKeptReadAnswersWhatAFullReadAnswers(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var rows []spec.SpoolEvent
	agent := 0
	add := func(id string, at time.Time) {
		rows = append(rows, spec.SpoolEvent{ID: id, TS: at, Agent: []string{"hub", "builder-1", "builder-2"}[agent%3]})
		agent++
	}
	for i := range 48 {
		add("r"+string(rune('A'+i%26))+string(rune('a'+i/26)), t0.Add(-time.Duration(i)*30*time.Minute))
	}
	rows = append(rows, spec.SpoolEvent{ID: "old", TS: t0.Add(-23*time.Hour - 50*time.Minute), Agent: "lead"}) // lead's one row, which passes the edge
	full, after := 0, 0
	failAfter, uncounted := false, false
	h := heldRows{rows: &rows, full: &full, after: &after, failAfter: &failAfter, uncounted: &uncounted}
	ev := Events{List: onList, Reads: func(string) spec.EngineReads { return h }}
	k := &KeptEvents{Events: ev}
	now := t0
	round := func(name string, wantFull bool) {
		t.Helper()
		before := full
		got, err := k.Split("acme", now.Add(-24*time.Hour), now)
		if err != nil {
			t.Fatal(err)
		}
		fullReads := full - before
		want, _ := ev.Between("acme", now.Add(-24*time.Hour), now)
		full--
		if g, w := splitIDs(got.ByAgent), splitIDs(SplitByAgent(want.Events)); !reflect.DeepEqual(g, w) || len(got.Unread) != 0 {
			t.Errorf("%s: the kept read is %q (unread %v), a full read %q", name, g, got.Unread, w)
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
	if got, _ := k.Split("acme", now.Add(-24*time.Hour), now); len(got.Unread) == 0 || len(got.ByAgent) != 0 {
		t.Errorf("a read that failed: %+v, want it unread and no rows", got)
	}
	round("the round after a failed read", false)
	k = &KeptEvents{Events: ev}
	round("a new reader, as after a restart", true)
	now = now.Add(48 * time.Hour)
	round("every row past the edge", true)
	add("after a quiet day", now)
	now = now.Add(time.Minute)
	round("a row after a window that held none", true)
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
		got, err := k.Split("acme", at.Add(-time.Hour), at.Add(time.Hour))
		if err != nil || splitIDs(got.ByAgent)[""] != "a" {
			t.Fatalf("got %q, %v", splitIDs(got.ByAgent), err)
		}
	}
	if _, err := (&KeptEvents{}).Split("acme", at, at); err == nil {
		t.Error("a KeptEvents with no reads read something")
	}
}
