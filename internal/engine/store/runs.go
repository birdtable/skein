//go:build cgo

package store

// engine_runs, written by the machine database's one writer.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.EngineRuns = (*Writer)(nil)

// PutEngineRun is spec.EngineRuns', on engine_runs: a run with no stop has
// both columns null. A run that stopped by itself is one told to stop, with
// rested set, since stop_reason's check takes no word of its own for it.
func (w *Writer) PutEngineRun(ctx context.Context, r spec.EngineRun) error {
	if err := r.Check(); err != nil {
		return err
	}
	var stopped sql.NullTime
	if !r.StoppedAt.IsZero() {
		stopped = sql.NullTime{Time: r.StoppedAt.UTC(), Valid: true}
	}
	reason, rested := r.StopReason, r.StopReason == spec.EngineStopRested
	if rested {
		reason = spec.EngineStopCommand
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO engine_runs (machine, started_at, started_by, last_seen_at, stopped_at, stop_reason, rested)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (machine, started_at) DO UPDATE SET
			last_seen_at = excluded.last_seen_at, stopped_at = excluded.stopped_at, stop_reason = excluded.stop_reason, rested = excluded.rested`,
			r.Machine, r.StartedAt.UTC(), r.StartedBy, r.LastSeenAt.UTC(), stopped, null(reason), rested)
		if err != nil {
			return fmt.Errorf("record the Engine's run on %s from %s: %w", r.Machine, r.StartedAt.UTC().Format(time.RFC3339), refusedRow(err))
		}
		return nil
	})
}

// RunsOfEngine is spec.EngineRuns', read from the database directly: what
// has committed.
func (w *Writer) RunsOfEngine(ctx context.Context, machine string) (out []spec.EngineRun, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT started_at, started_by, last_seen_at, stopped_at, stop_reason, coalesce(rested, false) FROM engine_runs
		WHERE machine = ? ORDER BY started_at`, machine)
	if err != nil {
		return nil, fmt.Errorf("read the Engine's runs on %s: %w", machine, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		r := spec.EngineRun{Machine: machine}
		var stopped sql.NullTime
		var reason sql.NullString
		var rested bool
		if err := rows.Scan(&r.StartedAt, &r.StartedBy, &r.LastSeenAt, &stopped, &reason, &rested); err != nil {
			return nil, fmt.Errorf("read the Engine's runs on %s: %w", machine, err)
		}
		r.StartedAt, r.LastSeenAt, r.StopReason = r.StartedAt.UTC(), r.LastSeenAt.UTC(), reason.String
		if rested {
			r.StopReason = spec.EngineStopRested
		}
		if stopped.Valid {
			r.StoppedAt = stopped.Time.UTC()
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
