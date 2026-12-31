//go:build cgo

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/watch"
)

// windowRows is a fleet's database that counts what is read of its events:
// the reads of the window from its start, and the rows given.
type windowRows struct {
	*store.Writer
	whole, given int
}

func (c *windowRows) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	got, err := c.Writer.EventsOfKind(ctx, project, kind, from, to)
	c.whole++
	c.given += len(got)
	return got, err
}

func (c *windowRows) EventPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error) {
	got, more, err := c.Writer.EventPage(ctx, project, kind, from, to, after)
	if after == nil {
		c.whole++
	}
	c.given += len(got)
	return got, more, err
}

// windowDirs are skein's folders under a root of the test's own.
func windowDirs(tb testing.TB) paths.Dirs {
	tb.Helper()
	root := testkit.ShortDir(tb)
	return paths.Dirs{Home: root, Config: root, State: filepath.Join(root, "state")}
}

// openWindow opens fleet's database under d, and closes it as tb ends.
func openWindow(tb testing.TB, d paths.Dirs, fleet string) *windowRows {
	tb.Helper()
	db, err := databases{dirs: d}.Fleet(tb.Context(), fleet)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	b, ok := db.(startsBound)
	if !ok {
		tb.Fatalf("%s's database is a %T", fleet, db)
	}
	return &windowRows{Writer: b.Writer}
}

// wireWindow hands the fleets' rows to an Engine's own readers, as its start
// does.
func wireWindow(tb testing.TB, d paths.Dirs, by map[string]*windowRows) {
	tb.Helper()
	rows := &ownRows{}
	rows.hand(func(_ context.Context, fleet string, _ bool) (door.Rows, error) { return by[fleet], nil })
	wireSeams(rows, d.State, tb.Logf)
}

// The Engine's rounds hold a fleet's window: a round over an unchanged one
// reads no row, and one new event is the one row the next round reads. A row
// that lands late, one deleted, an Engine started again and a loop that ended
// each give the whole window again, and each round's rows are the store's. A
// second fleet of the same Engine has its own.
//
// What it costs when this fails: every round of every fleet reads a day of
// events out of the database again, most of what the Engine allocates; or a
// round judges the fleet on rows it missed, holds twice or took from another.
func TestTheEnginesRoundsHoldAFleetsWindow(t *testing.T) { //nolint:paralleltest // it wires the program's events
	d := windowDirs(t)
	by := map[string]*windowRows{"acme": openWindow(t, d, "acme"), "tidy": openWindow(t, d, "tidy")}
	wireWindow(t, d, by)
	now := time.Now().UTC().Truncate(time.Second)
	put := func(fleet, id, src string, at time.Time) {
		t.Helper()
		// the same agent and session in both fleets, which a mixed window would join
		e := spec.SpoolEvent{ID: id, TS: at, Project: fleet, Machine: "box", Agent: "builder-2", Session: "s-1", Kind: spec.SpoolToolAfter, Src: src, Data: map[string]any{"tool": "Bash"}}
		if err := by[fleet].PutEvent(t.Context(), e, nil); err != nil {
			t.Fatal(err)
		}
	}
	round := func(name, fleet string, whole, given int) {
		t.Helper()
		now = now.Add(time.Second)
		c := by[fleet]
		c.whole, c.given = 0, 0
		got, err := statusread.WiredSplit(d, fleet, now.Add(-24*time.Hour), now, watch.Pare)
		if err != nil || len(got.Unread) != 0 {
			t.Fatalf("%s: unread %v, %v", name, got.Unread, err)
		}
		if c.whole != whole || c.given != given {
			t.Errorf("%s: %d reads of the whole window and %d rows, want %d and %d", name, c.whole, c.given, whole, given)
		}
		want, err := c.Writer.EventsOfKind(t.Context(), fleet, "", now.Add(-24*time.Hour), now)
		if err != nil {
			t.Fatal(err)
		}
		if g, w := idsBy(got.ByAgent), idsBy(statusread.SplitByAgent(want)); !reflect.DeepEqual(g, w) {
			t.Errorf("%s: the round's rows are %v, the store's %v", name, g, w)
		}
	}
	for i := range 5 {
		put("acme", fmt.Sprintf("a%d", i), "hook", now.Add(time.Duration(i-10)*time.Hour))
	}
	put("tidy", "t0", "hook", now.Add(-time.Hour))

	round("the first round", "acme", 1, 5)
	round("an unchanged window", "acme", 0, 0)
	round("another fleet's first round", "tidy", 1, 1)
	put("acme", "a5", "hook", now)
	round("one new event", "acme", 0, 1)
	round("the other fleet, unchanged", "tidy", 0, 0)
	put("acme", "late", "edges", now.Add(-3*time.Hour))
	round("a row that landed late", "acme", 1, 7)
	round("after the late row", "acme", 0, 0)
	if _, err := by["acme"].TrimEdges(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	round("a row deleted", "acme", 1, 6)

	if err := by["acme"].Close(); err != nil {
		t.Fatal(err)
	}
	by["acme"] = openWindow(t, d, "acme")
	wireWindow(t, d, by)
	round("an Engine started again", "acme", 1, 6)
	round("its next round", "acme", 0, 0)
	statusread.ForgetSplit(d, "acme")
	round("a loop that ended", "acme", 1, 6)
}

// idsBy is each agent's row ids, in their order.
func idsBy(by map[string][]spec.SpoolEvent) map[string][]string {
	out := map[string][]string{}
	for agent, rows := range by {
		for _, e := range rows {
			out[agent] = append(out[agent], e.ID)
		}
	}
	return out
}

// BenchmarkARoundsWindow is a round's read of a busy day, 100,000 events of
// 17 agents in the store, with 30 landed since the round before: whole, as
// every round read it once, and kept, as WiredSplit reads it.
func BenchmarkARoundsWindow(b *testing.B) {
	d := windowDirs(b)
	c := openWindow(b, d, "acme")
	wireWindow(b, d, map[string]*windowRows{"acme": c})
	now, n := time.Now().UTC().Truncate(time.Second), 0
	land := func(count int, gap time.Duration) {
		b.Helper()
		puts := make([]store.EventPut, 0, count)
		for range count {
			now = now.Add(gap)
			e := spec.SpoolEvent{
				ID: fmt.Sprintf("r%07d", n), TS: now, Project: "acme", Machine: "box", Agent: fmt.Sprintf("builder-%d", n%17), Session: fmt.Sprintf("s-%d", n%17),
				Kind: spec.SpoolToolAfter, Src: "hook", Native: "PostToolUse",
				Data: map[string]any{"tool": "Bash", "call": fmt.Sprintf("toolu_%d", n), "target": "go test ./internal/watch -run TestEventsOf", "ms": json.Number("1200")},
			}
			puts = append(puts, store.EventPut{Event: e})
			n++
		}
		if err := c.PutEvents(b.Context(), puts); err != nil {
			b.Fatal(err)
		}
	}
	for range 100 {
		land(1000, 800*time.Millisecond)
	}
	read := map[string]func() (int, error){
		"whole": func() (int, error) {
			got, err := c.Writer.EventsOfKind(b.Context(), "acme", "", now.Add(-24*time.Hour), now)
			return len(statusread.SplitByAgent(got)), err
		},
		"kept": func() (int, error) {
			got, err := statusread.WiredSplit(d, "acme", now.Add(-24*time.Hour), now, watch.Pare)
			return len(got.ByAgent), err
		},
	}
	for _, name := range []string{"whole", "kept"} {
		b.Run(name, func(b *testing.B) {
			statusread.ForgetSplit(d, "acme")
			before := heldBytes()
			if _, err := read[name](); err != nil {
				b.Fatal(err)
			}
			held := heldBytes() - before // what the round leaves in memory for the next
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				land(30, 100*time.Millisecond)
				b.StartTimer()
				if agents, err := read[name](); err != nil || agents != 17 {
					b.Fatalf("%d agents, %v", agents, err)
				}
			}
			b.ReportMetric(float64(held)/(1<<20), "MB-held")
		})
	}
}

// heldBytes is what is live on the heap.
func heldBytes() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}
