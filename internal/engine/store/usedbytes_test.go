//go:build cgo

package store

import (
	"strings"
	"testing"
	"time"
)

// A database's used bytes are its rows' blocks: they grow as rows are
// written and fall once a delete is checkpointed, where the file's size
// falls only when it is compacted, so the size limit's steps know when to
// stop.
//
// What it costs when this fails: the size limit deletes every row a sweep
// may, step after step, waiting on a file that only compaction shrinks.
func TestADatabasesUsedBytesFallWhenADeleteIsCheckpointed(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	empty, err := w.UsedBytes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src, native) SELECT 'e' || i, now(), 'engine', 'skein', ? || i FROM range(20000) t(i)`, strings.Repeat("x", 400))
	sqlExec(t, w, `CHECKPOINT`)
	full, err := w.UsedBytes(t.Context())
	if err != nil || full <= empty {
		t.Fatalf("20,000 rows written: %d used bytes (%v), from %d empty", full, err, empty)
	}
	sqlExec(t, w, `DELETE FROM events`)
	sqlExec(t, w, `CHECKPOINT`)
	if after, err := w.UsedBytes(t.Context()); err != nil || after >= full {
		t.Errorf("after the delete and a checkpoint: %d used bytes (%v), want under %d", after, err, full)
	}
}

// TrimEdges deletes the rows of skein's outside calls written before its
// cut-off, to the hour and not by whole days, leaves every other row and
// the days' rollups, and checkpoints, so the used bytes fall at once.
//
// What it costs when this fails: on a file whose calls are all today's the
// size limit deletes nothing, or deletes what is not a call's row.
func TestTrimEdgesDeletesTheCallsBeforeItsHourAndFreesTheirBlocks(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	// 300,000 calls in the order they were written, one each 96 ms from
	// 11:00Z to 19:00Z: more than two of DuckDB's row groups, so the trim
	// empties whole ones.
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src, native) SELECT 'c' || i, TIMESTAMPTZ '2026-12-10 11:00:00+00' + to_milliseconds(i * 96), 'skein.edge.git.status', 'edges', 'n' || i FROM range(300000) t(i)`)
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src) VALUES ('day', TIMESTAMPTZ '2026-12-09 00:00:00+00', 'skein.edge.git.status', 'edges-day'), ('hook', TIMESTAMPTZ '2026-12-10 11:00:00+00', 'engine', 'skein')`)
	sqlExec(t, w, `CHECKPOINT`)
	full, err := w.UsedBytes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	cut := time.Date(2026, 12, 10, 17, 0, 0, 0, time.UTC)
	s, err := w.TrimEdges(t.Context(), cut)
	if err != nil {
		t.Fatal(err)
	}
	if s.Deleted != 225000 {
		t.Errorf("TrimEdges deleted %d rows, want the 225,000 calls before 17:00Z", s.Deleted)
	}
	var left, others int
	if err := w.s.db.QueryRowContext(t.Context(), `SELECT count(*) FILTER (WHERE src = 'edges'), count(*) FILTER (WHERE src <> 'edges') FROM events`).Scan(&left, &others); err != nil {
		t.Fatal(err)
	}
	if left != 75000 || others != 2 {
		t.Errorf("%d calls and %d other rows left, want 75,000 and the rollup and the hook's", left, others)
	}
	if after, err := w.UsedBytes(t.Context()); err != nil || after >= full {
		t.Errorf("after the trim: %d used bytes (%v), want under %d with no checkpoint of the test's own", after, err, full)
	}
}
