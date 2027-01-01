//go:build cgo

package store

// job_runs, the job history, written by the machine database's one writer.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.JobHistory = (*Writer)(nil)

// KeepJobRun is spec.JobHistory's, on job_runs: the row and the drop of
// the runs past before commit in one transaction.
func (w *Writer) KeepJobRun(ctx context.Context, r spec.JobRun, before time.Time) error {
	if err := r.Check(); err != nil {
		return err
	}
	var ended sql.NullTime
	if r.EndedAt != nil {
		ended = sql.NullTime{Time: r.EndedAt.UTC(), Valid: true}
	}
	var exit sql.NullInt64
	if r.Exit != nil {
		exit = sql.NullInt64{Int64: int64(*r.Exit), Valid: true}
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO job_runs (machine, job, slot, started_at, queued_at, ended_at, "exit",
			project, agent, kind, priority, command, load_start, load_end, pressure_start, pressure_end,
			cpu_s, rss_peak, load_max, load_mean, load_suspect, tree, proves)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (machine, job, slot, started_at) DO UPDATE SET
			ended_at = excluded.ended_at, "exit" = excluded."exit", load_end = excluded.load_end, pressure_end = excluded.pressure_end,
			cpu_s = excluded.cpu_s, rss_peak = excluded.rss_peak, load_max = excluded.load_max, load_mean = excluded.load_mean,
			load_suspect = excluded.load_suspect, tree = excluded.tree`,
			r.Machine, r.Job, r.Slot, r.StartedAt.UTC(), r.QueuedAt.UTC(), ended, exit,
			null(r.Project), null(r.Agent), null(r.Kind), r.Priority, r.Command,
			nullFloat(r.LoadStart), nullFloat(r.LoadEnd), null(r.PressureStart), null(r.PressureEnd),
			nullFloat(r.CPUS), nullInt(r.RSSPeak), nullFloat(r.LoadMax), nullFloat(r.LoadMean), r.LoadSuspect,
			null(r.Tree), null(r.Proves))
		if err != nil {
			return fmt.Errorf("record the %s run on %s from %s: %w", r.Job, r.Machine, r.StartedAt.UTC().Format(time.RFC3339), refusedRow(err))
		}
		if before.IsZero() {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM job_runs WHERE machine = ? AND started_at < ?`, r.Machine, before.UTC()); err != nil {
			return fmt.Errorf("drop the job runs on %s from before %s: %w", r.Machine, before.UTC().Format(time.RFC3339), err)
		}
		return nil
	})
}

// JobRuns is spec.JobHistory's, read from the database directly: what has
// committed. The order is the table's key past its machine, so a page read
// after the last run of the one before starts at the next.
func (w *Writer) JobRuns(ctx context.Context, ask spec.JobRunsAsk) (out []spec.JobRun, err error) {
	var after spec.JobRunKey
	if ask.After != nil {
		after = *ask.After
	}
	rows, err := w.s.db.QueryContext(ctx, `SELECT `+jobRunColumns+` FROM job_runs
		WHERE machine = ? AND started_at >= ? AND (? = '' OR agent = ?) AND (NOT ? OR load_suspect)
			AND (? OR started_at > ? OR (started_at = ? AND (job > ? OR (job = ? AND slot > ?))))
		QUALIFY row_number() OVER (ORDER BY started_at, job, slot) <= ?
		ORDER BY started_at, job, slot`,
		ask.Machine, ask.Since.UTC(), ask.Agent, ask.Agent, ask.LoadSuspect,
		ask.After == nil, after.StartedAt.UTC(), after.StartedAt.UTC(), after.Job, after.Job, after.Slot, limitOf(ask.Limit))
	if err != nil {
		return nil, fmt.Errorf("read the job runs on %s: %w", ask.Machine, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		r, err := scanJobRun(rows, ask.Machine)
		if err != nil {
			return nil, fmt.Errorf("read the job runs on %s: %w", ask.Machine, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// JobPeaks is spec.JobHistory's, as JobRuns reads.
func (w *Writer) JobPeaks(ctx context.Context, ask spec.JobPeaksAsk) (out []spec.JobPeak, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT job, max(rss_peak) FROM (
			SELECT job, rss_peak FROM job_runs WHERE machine = ? AND started_at >= ? AND rss_peak IS NOT NULL
			QUALIFY row_number() OVER (PARTITION BY job ORDER BY started_at DESC, slot DESC) <= ?)
		GROUP BY job ORDER BY job`, ask.Machine, ask.Since.UTC(), ask.Runs)
	if err != nil {
		return nil, fmt.Errorf("read the job peaks on %s: %w", ask.Machine, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var p spec.JobPeak
		if err := rows.Scan(&p.Job, &p.RSSPeak); err != nil {
			return nil, fmt.Errorf("read the job peaks on %s: %w", ask.Machine, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// LastProof is spec.JobHistory's, as JobRuns reads. Its WHERE finds the runs
// spec.JobProofAsk's Asks names, which judges the one found again.
func (w *Writer) LastProof(ctx context.Context, ask spec.JobProofAsk) (spec.JobRun, bool, error) {
	r, err := scanJobRun(w.s.db.QueryRowContext(ctx, `SELECT `+jobRunColumns+` FROM job_runs
		WHERE machine = ? AND started_at >= ? AND proves = ? AND "exit" = 0 AND starts_with(tree, ?) AND (? = '' OR command = ?)
		QUALIFY row_number() OVER (ORDER BY started_at DESC, job DESC, slot DESC) <= 1`,
		ask.Machine, ask.Since.UTC(), ask.Tier, ask.Tree, ask.Command, ask.Command), ask.Machine)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return spec.JobRun{}, false, nil
	case err != nil:
		return spec.JobRun{}, false, fmt.Errorf("read the run on %s that proves %s: %w", ask.Machine, ask.Tier, err)
	case !ask.Asks(r):
		return spec.JobRun{}, false, nil
	}
	return r, true, nil
}

// jobRunColumns are the columns scanJobRun reads, in its order.
const jobRunColumns = `job, slot, started_at, queued_at, ended_at, "exit", project, agent, kind,
	priority, command, load_start, load_end, pressure_start, pressure_end,
	cpu_s, rss_peak, load_max, load_mean, load_suspect, tree, proves`

// scanJobRun is the run of machine one row of jobRunColumns holds.
func scanJobRun(row interface{ Scan(dest ...any) error }, machine string) (spec.JobRun, error) {
	r := spec.JobRun{Machine: machine}
	var ended sql.NullTime
	var exit sql.NullInt64
	var project, agent, kind, pStart, pEnd, tree, proves sql.NullString
	var lStart, lEnd, cpu, lMax, lMean sql.NullFloat64
	var rss sql.NullInt64
	var suspect sql.NullBool
	if err := row.Scan(&r.Job, &r.Slot, &r.StartedAt, &r.QueuedAt, &ended, &exit, &project, &agent, &kind,
		&r.Priority, &r.Command, &lStart, &lEnd, &pStart, &pEnd, &cpu, &rss, &lMax, &lMean, &suspect, &tree, &proves); err != nil {
		return spec.JobRun{}, err //nolint:wrapcheck // each caller says which read it was
	}
	r.StartedAt, r.QueuedAt = r.StartedAt.UTC(), r.QueuedAt.UTC()
	if ended.Valid {
		t := ended.Time.UTC()
		r.EndedAt = &t
	}
	if exit.Valid {
		x := int(exit.Int64)
		r.Exit = &x
	}
	r.Project, r.Agent, r.Kind, r.PressureStart, r.PressureEnd = project.String, agent.String, kind.String, pStart.String, pEnd.String
	r.LoadStart, r.LoadEnd = floatOf(lStart), floatOf(lEnd)
	r.CPUS, r.LoadMax, r.LoadMean = floatOf(cpu), floatOf(lMax), floatOf(lMean)
	r.LoadSuspect = suspect.Valid && suspect.Bool
	if rss.Valid {
		r.RSSPeak = &rss.Int64
	}
	r.Tree, r.Proves = tree.String, proves.String
	return r, nil
}

// nullFloat is f as a column takes it: NULL for nil.
func nullFloat(f *float64) sql.NullFloat64 {
	if f == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *f, Valid: true}
}

// nullInt is n as a column takes it: NULL for nil.
func nullInt(n *int64) sql.NullInt64 {
	if n == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *n, Valid: true}
}

// floatOf is a column's f: nil for NULL.
func floatOf(f sql.NullFloat64) *float64 {
	if !f.Valid {
		return nil
	}
	return &f.Float64
}
