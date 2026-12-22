//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// PutProbe is spec.ProbeRecord's, on probe_runs.
func (w *Writer) PutProbe(ctx context.Context, project string, st spec.ProbeState) error {
	if project == "" {
		return errors.New("a probe's state names its project")
	}
	if err := st.Check(); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO probe_runs (project, name, last_run_at, failing_since, code, output, unread, why)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (project, name) DO UPDATE SET last_run_at = excluded.last_run_at, failing_since = excluded.failing_since,
				code = excluded.code, output = excluded.output, unread = excluded.unread, why = excluded.why`,
			project, st.Name, st.LastRun.UTC(), nullTime(st.FailingSince), st.Code, st.Output, st.Unread, st.Why)
		if err != nil {
			return fmt.Errorf("put probe %s's state: %w", st.Name, err)
		}
		return nil
	})
}

// Probes is spec.ProbeRecord's, read from the database directly: what has
// committed.
func (w *Writer) Probes(ctx context.Context, project string) (out []spec.ProbeState, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT name, last_run_at, failing_since, code, output, unread, why FROM probe_runs
		WHERE project = ? ORDER BY name`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's probes: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var st spec.ProbeState
		var failing sql.NullTime
		if err := rows.Scan(&st.Name, &st.LastRun, &failing, &st.Code, &st.Output, &st.Unread, &st.Why); err != nil {
			return nil, fmt.Errorf("read %s's probes: %w", project, err)
		}
		st.LastRun = st.LastRun.UTC()
		if failing.Valid {
			st.FailingSince = failing.Time.UTC()
		}
		out = append(out, st)
	}
	return out, rows.Err()
}
