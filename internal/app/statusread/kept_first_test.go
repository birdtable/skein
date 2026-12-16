package statusread

import (
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// pagedRows is an Engine's rows handed a page of 500 at a time, as the door
// hands them: EventsOfKind joins the pages as the client does, and
// EventsEach, which only pagedRows with each set has, hands them on.
type pagedRows struct {
	spec.EngineReads
	rows *[]spec.SpoolEvent
}

func (p pagedRows) EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error) {
	var out []spec.SpoolEvent
	err := p.each(ctx, func(page []spec.SpoolEvent) error {
		out = append(out, page...)
		return nil
	})
	return out, err
}

func (p pagedRows) each(_ context.Context, fn func([]spec.SpoolEvent) error) error {
	rows := *p.rows
	for len(rows) > 0 {
		n := min(500, len(rows))
		if err := fn(rows[:n]); err != nil {
			return err
		}
		rows = rows[n:]
	}
	return nil
}

type eachRows struct{ pagedRows }

func (e eachRows) EventsEach(ctx context.Context, _, _ string, _, _ time.Time, fn func([]spec.SpoolEvent) error) error {
	return e.each(ctx, fn)
}

// A new reader's first read of the window keeps each row where it belongs
// as its page arrives: it allocates well under what joining every page into
// one slice and splitting that by agent does, and answers the same rows.
//
// What it costs when this fails: a restarted worker's first round allocates
// the day of events as one slice grown page by page, and again split by
// agent, before it keeps it once: 37 MB against 16 for 20,000 rows, at the
// 256 MiB the worker is held to.
func TestAFirstReadKeepsEachRowAsItsPageArrives(t *testing.T) { //nolint:paralleltest // serial: it reads the process's allocation, which a test beside it would add to
	const n = 20_000
	t0 := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	rows := make([]spec.SpoolEvent, 0, n)
	for i := range n {
		rows = append(rows, spec.SpoolEvent{ID: fmt.Sprintf("r%06d", i), TS: t0.Add(time.Duration(i) * 4 * time.Second), Agent: fmt.Sprintf("builder-%d", i%42), Kind: spec.SpoolToolBefore})
	}
	now := rows[n-1].TS
	cold := func(reads spec.EngineReads) (uint64, Split) {
		k := &KeptEvents{List: onList, Reads: func(string) spec.EngineReads { return reads }}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		got, err := k.Split("acme", now.Add(-24*time.Hour), now)
		runtime.ReadMemStats(&after)
		if err != nil || len(got.Unread) > 0 {
			t.Fatalf("a first read: %v %v", got.Unread, err)
		}
		return after.TotalAlloc - before.TotalAlloc, got
	}
	whole, wantSplit := cold(pagedRows{rows: &rows})
	paged, gotSplit := cold(eachRows{pagedRows{rows: &rows}})
	if a, b := splitIDs(gotSplit.ByAgent), splitIDs(wantSplit.ByAgent); !equalIDs(a, b) {
		t.Errorf("the paged read keeps other rows than the whole one")
	}
	t.Logf("a first read of %d rows allocated %d bytes by pages, %d joined and split", n, paged, whole)
	if paged*10 > whole*7 {
		t.Errorf("a first read by pages allocated %d bytes, over 70%% of the %d the whole read's joined slice and split take", paged, whole)
	}
}

func equalIDs(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
