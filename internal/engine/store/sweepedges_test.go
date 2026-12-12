//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/schema/record"
)

// The edge sweep rolls each whole day of skein's outside calls up into one
// row a kind and outcome, then deletes the day's rows: a successful call's
// at its cut-off, a failed one's at its own, later. The edges' sums read the
// same count before and after, and a second sweep changes nothing.
//
// What it costs when this fails: the machine's record grows by every call
// skein makes, about 60 MB an hour, or an old day reads as no calls at all.
func TestTheEdgeSweepKeepsADaysSumsAndDeletesItsRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, err := OpenMachineWriter(ctx, paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	kind := spec.Kind("engineclient", "instance-read")
	edge := func(id string, at time.Time, outcome string, count int64, ns int64) spec.SpoolEvent {
		d := map[string]any{"adapter": "engineclient", "op": "instance-read", "outcome": outcome, "target": "skein", "duration_ns": ns}
		if count > 0 {
			d["count"] = count
		}
		return spec.SpoolEvent{ID: id, TS: at, Kind: kind, Src: edgeSrc, Machine: "box", Data: d}
	}
	if err := w.PutMachineEvents(ctx, []spec.SpoolEvent{
		edge("a", day.Add(time.Hour), "ok", 1000, 1000*400_000),
		edge("b", day.Add(2*time.Hour), "ok", 0, 2_000_000),
		edge("c", day.Add(3*time.Hour), "error", 0, 9_000_000),
		edge("d", day.Add(50*time.Hour), "ok", 0, 1_000_000), // a later day, inside the window
	}); err != nil {
		t.Fatal(err)
	}
	sums := func() map[string]int64 {
		got, err := w.MachineEventSums(ctx, spec.EdgeKindPrefix, day.Add(-time.Hour), day.Add(72*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]int64{}
		for _, s := range got {
			m[string(s.Outcome)] += int64(s.Count)
		}
		return m
	}
	rows := func() (raw, rolled int) {
		if err := w.s.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE src = 'edges'), count(*) FILTER (WHERE src = 'edges-day') FROM events`).Scan(&raw, &rolled); err != nil {
			t.Fatal(err)
		}
		return raw, rolled
	}
	before := sums()
	if before["ok"] != 1002 || before["error"] != 1 {
		t.Fatalf("the sums before the sweep are %v", before)
	}
	// the ok cut-off past the first day, the failed one not yet
	if _, err := w.SweepEdges(ctx, day.Add(30*time.Hour), day.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if raw, rolled := rows(); raw != 2 || rolled != 1 {
		t.Errorf("after the ok cut-off: %d edge rows and %d rollups, want the failed call and the later day's, and one rollup", raw, rolled)
	}
	if got := sums(); got["ok"] != before["ok"] || got["error"] != before["error"] {
		t.Errorf("the sums moved with the sweep: %v, were %v", got, before)
	}
	// both cut-offs past the first day, twice
	for range 2 {
		if _, err := w.SweepEdges(ctx, day.Add(30*time.Hour), day.Add(30*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if raw, rolled := rows(); raw != 1 || rolled != 2 {
		t.Errorf("after both cut-offs, twice: %d edge rows and %d rollups, want the later day's row and two rollups", raw, rolled)
	}
	if got := sums(); got["ok"] != before["ok"] || got["error"] != before["error"] {
		t.Errorf("the sums moved with the sweep: %v, were %v", got, before)
	}
	var p50 int64
	if err := w.s.db.QueryRowContext(ctx, `SELECT CAST(fields->>'p50_ns' AS BIGINT) FROM events WHERE src = 'edges-day' AND fields->>'outcome' = 'ok'`).Scan(&p50); err != nil || p50 != 1_200_000 {
		t.Errorf("the ok rollup's median is %d (%v), want 1.2 ms: the sum row's mean of 0.4 ms and the 2 ms call", p50, err)
	}
}

// The sweep drops the parser's checkpoint of a file gone or not read since
// its cut-off, and keeps a live file's: a checkpoint's state is up to 256 KB
// a file, and only a file that still grows is read on from it.
//
// What it costs when this fails: every transcript a fleet ever read keeps its
// parser's state for good, 10 to 40 MB a fleet and growing.
func TestTheSweepKeepsOnlyALiveFilesCheckpoint(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for i, src := range []struct {
		read time.Time
		gone bool
	}{{now, false}, {now.AddDate(0, 0, -5), false}, {now, true}} {
		id := i + 1
		var gone any
		if src.gone {
			gone = now
		}
		sqlExec(t, w, `INSERT INTO sources (id, machine, kind, path, first_read_at, last_read_at, gone_at) VALUES (?, 'box', 'transcript', ?, ?, ?, ?)`,
			id, fmt.Sprintf("/t/%d.jsonl", id), src.read, src.read, gone)
		sqlExec(t, w, `INSERT INTO checkpoints (source_id, format, state, state_sum) VALUES (?, 1, 'x', 'x')`, id)
	}
	if _, err := w.SweepEdges(t.Context(), now.AddDate(0, 0, -2), now.AddDate(0, 0, -30)); err != nil {
		t.Fatal(err)
	}
	if n := rowCount(t, w, "checkpoints", `source_id = 1`); n != 1 {
		t.Error("the live file's checkpoint went")
	}
	if n := rowCount(t, w, "checkpoints", `source_id IN (2, 3)`); n != 0 {
		t.Errorf("%d checkpoints of a file unread for five days or gone were kept", n)
	}
}

// Every table of the record has a keeping rule, and every rule a table: how
// long a row is kept is decided table by table, never left to a default.
//
// What it costs when this fails: a new table is kept for good unsaid, and a
// database grows by it with no rule to read.
func TestEveryTableHasAKeepingRule(t *testing.T) {
	t.Parallel()
	named, keeping := map[string]bool{}, keeping()
	for _, tb := range record.Tables() {
		named[tb.Name] = true
		if keeping[tb.Name] == "" {
			t.Errorf("%s has no keeping rule in keeping.go", tb.Name)
		}
	}
	for name := range keeping {
		if !named[name] {
			t.Errorf("keeping.go has a rule for %s, which the record does not name", name)
		}
	}
}

// A read of the edges' sums while the sweep has rolled a day up and not yet
// deleted its rows, the two separate transactions, counts each call once,
// and a day read from its rollup says when its latest call was, not the
// day's start.
//
// What it costs when this fails: doctor --edges run beside the Engine's
// sweep counts a rolled-up day's calls twice, or says the last call of a
// quiet kind was at midnight.
func TestAReadBetweenTheSweepsRollUpAndItsDeletesCountsEachCallOnce(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenMachineWriter(ctx, paths.Dirs{State: isolate.TempDir(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	day := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	last := day.Add(17*time.Hour + 52*time.Minute + 29*time.Second + 123456*time.Microsecond)
	edge := func(id string, at time.Time, outcome string) spec.SpoolEvent {
		return spec.SpoolEvent{ID: id, TS: at, Kind: spec.Kind("git", "fetch"), Src: edgeSrc, Machine: "box",
			Data: map[string]any{"adapter": "git", "op": "fetch", "outcome": outcome, "target": "skein", "duration_ns": 1}}
	}
	if err := w.PutMachineEvents(ctx, []spec.SpoolEvent{
		edge("a", day.Add(time.Hour), "ok"), edge("b", last, "ok"), edge("c", day.Add(2*time.Hour), "failed"),
	}); err != nil {
		t.Fatal(err)
	}
	read := func(when string) {
		t.Helper()
		got, err := w.MachineEventSums(ctx, spec.EdgeKindPrefix, day.Add(-time.Hour), day.Add(72*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		calls := map[string]int{}
		var latest time.Time
		for _, s := range got {
			calls[string(s.Outcome)] += s.Count
			if s.Latest.After(latest) {
				latest = s.Latest
			}
		}
		if calls["ok"] != 2 || calls["failed"] != 1 || !latest.Equal(last) {
			t.Errorf("%s: %v calls, latest %s; want 2 ok and 1 failed, latest %s", when, calls, latest, last)
		}
	}
	read("before the sweep")
	// the roll-up of both classes, committed, and none of the deletes: a sweep
	// read between its transactions, or stopped there
	ok, failed := edgeClasses()
	for _, c := range []edgeClass{ok, failed} {
		if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, rollUp(c), day.Add(24*time.Hour))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	var raw, rolled int
	if err := w.s.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE src = 'edges'), count(*) FILTER (WHERE src = 'edges-day') FROM events`).Scan(&raw, &rolled); err != nil || raw != 3 || rolled != 2 {
		t.Fatalf("after the roll-up alone: %d edge rows and %d rollups (%v), want all 3 rows beside 2 rollups", raw, rolled, err)
	}
	read("between the roll-up and its deletes")
	if _, err := w.SweepEdges(ctx, day.Add(24*time.Hour), day.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	read("after the sweep")
}
