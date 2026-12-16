package statusread

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// sortedRows is an Engine's event table, oldest first, read past a cursor
// by a binary search, so a benchmark weighs the reader and not the fake.
type sortedRows struct {
	spec.EngineReads
	rows *[]spec.SpoolEvent
}

func (s sortedRows) EventsOfKind(_ context.Context, _, _ string, from, to time.Time) ([]spec.SpoolEvent, error) {
	return slices.Clone(*s.rows), nil
}

func (s sortedRows) EventsAfter(_ context.Context, _, _ string, from, to time.Time, c spec.EventCursor) ([]spec.SpoolEvent, int, bool, error) {
	rows := *s.rows
	start, _ := slices.BinarySearchFunc(rows, from, func(e spec.SpoolEvent, t time.Time) int { return e.TS.Compare(t) })
	i, _ := slices.BinarySearchFunc(rows, c, func(e spec.SpoolEvent, c spec.EventCursor) int {
		if n := e.TS.Compare(c.At); n != 0 {
			return n
		}
		if e.ID <= c.ID {
			return -1
		}
		return 1
	})
	return slices.Clone(rows[i:]), i - start, true, nil
}

// BenchmarkAKeptRound is one round's read of a 24 h window of 100,000 event
// rows, the size of a big fleet's day, with 30 rows landed since the round
// before: what the kept read allocates for a window it already holds.
func BenchmarkAKeptRound(b *testing.B) {
	t0 := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	rows := make([]spec.SpoolEvent, 0, 200000)
	for i := range 100000 {
		rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%06d", i), TS: t0.Add(time.Duration(i) * 800 * time.Millisecond), Agent: fmt.Sprintf("builder-%d", i%17), Kind: "tool.post"})
	}
	ev := Events{List: onList, Reads: func(string) spec.EngineReads { return sortedRows{rows: &rows} }}
	k := &KeptEvents{Events: ev}
	now := rows[len(rows)-1].TS
	if _, err := k.Split("acme", now.Add(-24*time.Hour), now); err != nil {
		b.Fatal(err)
	}
	n := len(rows)
	b.ReportAllocs()
	for b.Loop() {
		for range 30 {
			now = now.Add(time.Second)
			rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%06d", n), TS: now, Agent: "builder-1", Kind: "tool.post"})
			n++
		}
		got, err := k.Split("acme", now.Add(-24*time.Hour), now)
		if err != nil || len(got.Unread) > 0 || len(got.ByAgent) == 0 {
			b.Fatal(err, got.Unread)
		}
	}
}
