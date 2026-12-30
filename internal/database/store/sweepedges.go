//go:build cgo

package store

// The edge sweep: the record of skein's outside calls (src edges) rolled up
// a whole day at a time and its rows aged out, a successful call's at one
// cut-off and a failed one's at another. A day's rollup is an event of its
// own, src edges-day, one a kind, adapter, op, target, outcome and reason,
// whose count is the calls it holds: what reads the edges' sums
// (MachineEventSums) reads an old day from it as it read the rows, never as
// none (R5) and never twice: a day's rows still held beside its rollup, a
// sweep between its roll-up and its deletes, are read as the rollup alone.
// A rollup is kept for good.

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The src of an edge row, and of a day's rollup of them.
const (
	edgeSrc    = "edges"
	edgeDaySrc = "edges-day"
)

// edgeClass is the rows of one keeping period: a successful call's or a
// failed one's, as its outcome reads.
type edgeClass struct {
	name string
	cond string // a condition on an events row e
}

// The two classes of edge row, each its keeping period's.
func edgeClasses() (ok, failed edgeClass) {
	return edgeClass{"ok", `coalesce(e.fields->>'outcome', '') = 'ok'`},
		edgeClass{"failed", `coalesce(e.fields->>'outcome', '') <> 'ok'`}
}

// edgeRow is an events row e that is one of skein's outside calls of class c
// on a day before cut-off $1.
func edgeRow(c edgeClass) string {
	return `e.src = '` + edgeSrc + `' AND starts_with(e.kind, '` + spec.EdgeKindPrefix + `') AND e."at" < $1 AND ` + c.cond
}

// edgeDay is the UTC day of an events row e's time, as its rollup names it.
const edgeDay = `date_trunc('day', e."at" AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`

// rollupID is the id of a day's rollup, each part an SQL expression: the
// day, the class's name, and the group it sums (its project, kind, adapter,
// op, target, outcome and reason, in that order). The sweep writes it and
// the sums read it, so the two name a rollup alike.
func rollupID(day, class string, group []string) string {
	return `'` + edgeDaySrc + `:' || strftime(` + day + `, '%Y-%m-%d') || ':' || ` + class + ` || ':' || md5(concat_ws(':', ` +
		strings.Join(group, ", ") + `))`
}

// rolledUp is true of an events row e that is one of skein's outside calls
// whose day's rollup is written: the rollup counts it, so a read of the sums
// leaves the row out while the sweep has yet to delete it.
func rolledUp() string {
	ok, failed := edgeClasses()
	class := `CASE WHEN ` + ok.cond + ` THEN '` + ok.name + `' ELSE '` + failed.name + `' END`
	return `(e.src = '` + edgeSrc + `' AND starts_with(e.kind, '` + spec.EdgeKindPrefix + `') AND ` +
		rollupID(edgeDay, class, []string{"e.project", "e.kind", `coalesce(e.fields->>'adapter', '')`, `coalesce(e.fields->>'op', '')`,
			`coalesce(e.fields->>'target', '')`, `coalesce(e.fields->>'outcome', '')`, `coalesce(e.fields->>'reason', '')`}) +
		` IN (SELECT id FROM events WHERE src = '` + edgeDaySrc + `'))`
}

// SweepEdges rolls up each whole day before okBefore of successful calls, and
// before failedBefore of failed ones, then deletes those days' rows, a job of
// the intake a chunk, below every request. A day already rolled up is not
// rolled up again, so a sweep cut short is finished by the next. The
// cut-offs are taken to the start of their UTC day.
func (w *Writer) SweepEdges(ctx context.Context, okBefore, failedBefore time.Time) ([]spec.Swept, error) {
	var out []spec.Swept
	edgesOK, edgesFailed := edgeClasses()
	for _, c := range []struct {
		class  edgeClass
		cutoff time.Time
	}{{edgesOK, okBefore}, {edgesFailed, failedBefore}} {
		cutoff := c.cutoff.UTC().Truncate(24 * time.Hour)
		s, err := w.sweepEdgeClass(ctx, c.class, cutoff)
		if err != nil {
			return out, fmt.Errorf("sweep the %s calls' edge rows: %w", c.class.name, err)
		}
		out = append(out, s)
	}
	s, err := w.sweepCheckpoints(ctx, okBefore.UTC())
	if err != nil {
		return out, fmt.Errorf("sweep the parsers' checkpoints: %w", err)
	}
	if s.Deleted > 0 {
		out = append(out, s)
	}
	return out, nil
}

var _ spec.EdgeTrimmer = (*Writer)(nil)

// TrimEdges deletes the rows of skein's outside calls, ok and failed,
// written before before, a chunk at a time, and checkpoints, so the blocks
// they held are free: a size limit's step, which rolls up nothing of what it
// deletes and leaves the days' rollups as they are.
func (w *Writer) TrimEdges(ctx context.Context, before time.Time) (spec.Swept, error) {
	s := spec.Swept{Table: "events (calls, past the size limit)", Cutoff: before.UTC()}
	for {
		var n int64
		if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM events WHERE rowid IN (SELECT rowid FROM events
				WHERE src = '%s' AND "at" < ? LIMIT %d)`, edgeSrc, sweepChunk), before.UTC())
			if err != nil {
				return err
			}
			n, err = res.RowsAffected()
			return err
		}); err != nil {
			return s, fmt.Errorf("trim the calls' edge rows: %w", err)
		}
		s.Deleted += n
		if n < sweepChunk {
			break
		}
	}
	if s.Deleted == 0 {
		return s, nil
	}
	if _, err := w.s.db.ExecContext(ctx, `CHECKPOINT`); err != nil {
		return s, fmt.Errorf("checkpoint after the calls' trim: %w", err)
	}
	return s, nil
}

// sweepCheckpoints drops the parser's checkpoint of each file gone, or not
// read since cutoff: a checkpoint is worth its state (up to 256 KB) only to a
// file that still grows, an agent's live transcript. A file whose checkpoint
// went is read again from its start if it grows after all, and its facts,
// each written so the same fact put again keeps its row, are the same.
// A database with no checkpoints, the machine's, drops none.
func (w *Writer) sweepCheckpoints(ctx context.Context, cutoff time.Time) (spec.Swept, error) {
	s := spec.Swept{Table: "checkpoints", Cutoff: cutoff}
	var deleted int64
	err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error {
		held, err := tables(ctx, tx)
		if err != nil || !held["checkpoints"] || !held["sources"] {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE source_id IN
			(SELECT id FROM sources WHERE gone_at IS NOT NULL OR last_read_at < $1)`, cutoff)
		if err != nil {
			return err
		}
		deleted, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return s, err
	}
	s.Deleted = deleted
	return s, nil
}

// sweepEdgeClass rolls up and deletes c's edge rows before cutoff.
func (w *Writer) sweepEdgeClass(ctx context.Context, c edgeClass, cutoff time.Time) (spec.Swept, error) {
	s := spec.Swept{Table: "events (" + c.name + " calls)", Cutoff: cutoff}
	if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, rollUp(c), cutoff)
		return err
	}); err != nil {
		return s, fmt.Errorf("roll up: %w", err)
	}
	for {
		var n int64
		if err := w.queueIntake(ctx, func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, fmt.Sprintf(`DELETE FROM events WHERE rowid IN (SELECT e.rowid FROM events e WHERE %s LIMIT %d)`,
				edgeRow(c), sweepChunk), cutoff)
			if err != nil {
				return err
			}
			n, err = res.RowsAffected()
			return err
		}); err != nil {
			return s, err
		}
		s.Deleted += n
		if n < sweepChunk {
			return s, nil
		}
	}
}

// rollUp is the insert of c's rollups of every day before cut-off $1 that has
// none yet: one row a day, kind, adapter, op, target, outcome and reason, its
// count the calls (a sum row's count, else 1), its failures, the latest
// call's time in microseconds, and the median and 99th percentile of a
// call's time, a sum row weighing as one call of its mean. The id names the
// day, the class and the group (rollupID), so the insert is the same row
// however often it runs.
func rollUp(c edgeClass) string {
	return `INSERT INTO events (id, "at", project, kind, src, machine, fields)
SELECT ` + rollupID("day", "'"+c.name+"'", strings.Fields("project kind adapter op target outcome reason")) + `,
	day, project, kind, '` + edgeDaySrc + `', machine,
	json_object('adapter', adapter, 'op', op, 'target', target, 'outcome', outcome, 'reason', reason,
		'day', strftime(day, '%Y-%m-%d'), 'count', calls, 'failures', CASE WHEN outcome = 'ok' THEN 0 ELSE calls END,
		'latest_us', latest_us, 'p50_ns', p50, 'p99_ns', p99)
FROM (
	SELECT ` + edgeDay + ` AS day, e.project, e.kind, any_value(e.machine) AS machine,
		coalesce(e.fields->>'adapter', '') AS adapter, coalesce(e.fields->>'op', '') AS op,
		coalesce(e.fields->>'target', '') AS target, coalesce(e.fields->>'outcome', '') AS outcome,
		coalesce(e.fields->>'reason', '') AS reason,
		sum(coalesce(try_cast(e.fields->>'count' AS BIGINT), 1)) AS calls, epoch_us(max(e."at")) AS latest_us,
		CAST(quantile_cont(try_cast(e.fields->>'duration_ns' AS DOUBLE) / coalesce(try_cast(e.fields->>'count' AS BIGINT), 1), 0.5) AS BIGINT) AS p50,
		CAST(quantile_cont(try_cast(e.fields->>'duration_ns' AS DOUBLE) / coalesce(try_cast(e.fields->>'count' AS BIGINT), 1), 0.99) AS BIGINT) AS p99
	FROM events e WHERE ` + edgeRow(c) + `
	GROUP BY 1, 2, 3, 5, 6, 7, 8, 9
) g
ON CONFLICT (id) DO NOTHING`
}
