package perf

// The silent budget's rows an hour: what a fleet's database gains while
// nothing happens in it, by table, so a red names the table that moved. The
// count is read twice, a window apart, through a seam (ReadRows): the
// run reads the database's file with skein-database, which holds it, ended.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
)

// SilentRows is the rows a table gains in an hour, scaled from a window.
const SilentRows = "rows_per_hour"

// ReadRows is each table of a fleet's database and its count of rows.
type ReadRows func(ctx context.Context) (map[string]int64, error)

// SampleRows reads the rows at the window's start and again once it has
// passed, and is RowFigures of the two. A read that fails is an error at
// the start; at the end it leaves the fleet's figure unread, with why.
func SampleRows(ctx context.Context, read ReadRows, window time.Duration) ([]Figure, error) {
	before, err := read(ctx)
	if err != nil {
		return nil, fmt.Errorf("perf: the rows' first read: %w", err)
	}
	began := time.Now()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(window):
	}
	took := time.Since(began)
	after, err := read(ctx)
	if err != nil {
		return []Figure{{Name: SilentRows, Of: ofFleet, Unread: fmt.Sprintf("the second read failed: %v", err)}}, nil
	}
	return RowFigures(before, after, took), nil
}

// noTime is why a figure of a window that took no time is unread.
const noTime = "the window took no time"

// ofFleet is the Of of a rows figure that is the whole fleet's, which no table names.
const ofFleet = "fleet"

// RowFigures is a figure for each table either read holds, in name order:
// the rows it gained over took, scaled to an hour. A table that lost rows
// (a compaction, a prune) gained none: it is read as 0 gained, since rows
// removed are no rows written. A window that took no time leaves the
// fleet's figure unread.
func RowFigures(before, after map[string]int64, took time.Duration) []Figure {
	if took <= 0 {
		return []Figure{{Name: SilentRows, Of: ofFleet, Unread: noTime}}
	}
	names := slices.Sorted(maps.Keys(before))
	for t := range after {
		if _, ok := before[t]; !ok {
			names = append(names, t)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	out := make([]Figure, 0, len(names))
	for _, t := range names {
		gained := max(after[t]-before[t], 0)
		out = append(out, Figure{Name: SilentRows, Of: t, Read: true, Value: float64(gained) * float64(time.Hour) / float64(took)})
	}
	return out
}

// RowFiguresNet is RowFigures with the cold start's rows taken off: cold is
// what each table gained in one restart of the Engine with no window, which
// a window that began with a restart carries too. A table whose gain is
// below its cold start's is unread, saying so, never a clamped 0 (R5): the
// cold start was not the same twice, or a prune ran in the window.
func RowFiguresNet(before, after, cold map[string]int64, took time.Duration) []Figure {
	if took <= 0 {
		return []Figure{{Name: SilentRows, Of: ofFleet, Unread: noTime}}
	}
	out := RowFigures(before, after, took)
	for i, f := range out {
		net := after[f.Of] - before[f.Of] - cold[f.Of]
		if net < 0 {
			out[i] = Figure{Name: SilentRows, Of: f.Of, Unread: fmt.Sprintf("the window gained %d rows, fewer than the cold start's %d", after[f.Of]-before[f.Of], cold[f.Of])}
			continue
		}
		out[i].Value = float64(net) * float64(time.Hour) / float64(took)
	}
	return out
}
