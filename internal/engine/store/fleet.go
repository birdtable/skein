//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/duckdb/duckdb-go/v2"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The rows a fleet's Orchestrator writes in the fleet's database, the
// kernel's spec.Orchestrator, spec.Queued and spec.Timer, as the record
// schema declares them (schema/record, tables_live.go). The writes go
// through the Writer, in its transactions; the reads go to the database and
// see what has committed.

// errNoProject is a row handed in with no fleet.
var errNoProject = fmt.Errorf("%w: a fleet's row names no project", spec.ErrRefusedRow)

// refusedRow is err, marked spec.ErrRefusedRow where it is the record
// refusing the row: one of its tables' checks or keys.
func refusedRow(err error) error {
	var de *duckdb.Error
	if errors.As(err, &de) && de.Type == duckdb.ErrorTypeConstraint {
		return fmt.Errorf("%w: %w", spec.ErrRefusedRow, err)
	}
	return err
}

// PutOrchestrator records o as the fleet's Orchestrator, in place of the
// one recorded before. Where that moves the fleet's orchestration, to
// another place or machine, the move is a line on the ledger chain in the
// same transaction (orchestratorMoved); a round that writes the same place
// again adds none.
func (w *Writer) PutOrchestrator(ctx context.Context, o spec.Orchestrator) error {
	if o.Project == "" {
		return errNoProject
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		e, moved, err := orchestratorMoved(ctx, tx, o)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO fleet_orchestrator
			(project, place, machine, since, handed_from, protocol_version) VALUES (?, ?, ?, ?, ?, ?)`,
			o.Project, o.Place, null(o.Machine), o.Since.UTC(), null(o.HandedFrom), o.Protocol)
		if err != nil {
			return fmt.Errorf("record %s's orchestrator: %w", o.Project, refusedRow(err))
		}
		if !moved {
			return nil
		}
		return chainWrite(ctx, tx, o.Project, e)
	})
}

// Orchestrator is the fleet's recorded Orchestrator, and false when none is
// recorded.
func (w *Writer) Orchestrator(ctx context.Context, project string) (spec.Orchestrator, bool, error) {
	o := spec.Orchestrator{Project: project}
	var machine, from sql.NullString
	err := w.s.db.QueryRowContext(ctx,
		`SELECT place, machine, since, handed_from, protocol_version FROM fleet_orchestrator WHERE project = ?`,
		project).Scan(&o.Place, &machine, &o.Since, &from, &o.Protocol)
	if errors.Is(err, sql.ErrNoRows) {
		return spec.Orchestrator{}, false, nil
	}
	if err != nil {
		return spec.Orchestrator{}, false, fmt.Errorf("read %s's orchestrator: %w", project, err)
	}
	o.Machine, o.HandedFrom, o.Since = machine.String, from.String, o.Since.UTC()
	return o, true, nil
}

// PutQueued puts q in the fleet's queue at its Seq, in place of what was
// there.
func (w *Writer) PutQueued(ctx context.Context, q spec.Queued) error {
	if q.Project == "" {
		return errNoProject
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO queue
			(project, seq, action, agent, work_item, machine, not_before, state, attempts, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			q.Project, q.Seq, q.Action, q.Agent, null(q.WorkItem), null(q.Machine), nullTime(q.NotBefore),
			q.State, q.Attempts, q.CreatedAt.UTC())
		if err != nil {
			return fmt.Errorf("queue %s for %s in %s: %w", q.Action, q.Agent, q.Project, refusedRow(err))
		}
		return nil
	})
}

// Queued is what the fleet still has to do: its queue's rows not done, in
// Seq order.
func (w *Writer) Queued(ctx context.Context, project string) (out []spec.Queued, err error) {
	rs, err := w.s.db.QueryContext(ctx, `SELECT seq, action, agent, work_item, machine, not_before, state, attempts, created_at
		FROM queue WHERE project = ? AND state <> 'done' ORDER BY seq`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's queue: %w", project, err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	for rs.Next() {
		q := spec.Queued{Project: project}
		var item, machine sql.NullString
		var notBefore sql.NullTime
		if serr := rs.Scan(&q.Seq, &q.Action, &q.Agent, &item, &machine, &notBefore, &q.State, &q.Attempts, &q.CreatedAt); serr != nil {
			return nil, fmt.Errorf("read a row of %s's queue: %w", project, serr)
		}
		q.WorkItem, q.Machine, q.NotBefore, q.CreatedAt = item.String, machine.String, timeOf(notBefore), q.CreatedAt.UTC()
		out = append(out, q)
	}
	return out, rs.Err()
}

// PutTimer sets the fleet's timer t.Name to t, in place of what it was.
func (w *Writer) PutTimer(ctx context.Context, t spec.Timer) error {
	if t.Project == "" {
		return errNoProject
	}
	if t.Every < 0 {
		return fmt.Errorf("%w: timer %s of %s repeats every %s, which is no time", spec.ErrRefusedRow, t.Name, t.Project, t.Every)
	}
	var every sql.NullInt64
	if t.Every > 0 {
		every = sql.NullInt64{Int64: t.Every.Microseconds(), Valid: true}
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		// The driver binds no interval, so every goes in as microseconds.
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO timers
			(project, name, every, fires_at, action, agent, last_fired_at)
			VALUES (?, ?, to_microseconds(?), ?, ?, ?, ?)`,
			t.Project, t.Name, every, t.FiresAt.UTC(), t.Action, null(t.Agent), nullTime(t.LastFiredAt))
		if err != nil {
			return fmt.Errorf("set timer %s of %s: %w", t.Name, t.Project, refusedRow(err))
		}
		return nil
	})
}

// Timers are the fleet's timers, the next to fire first.
func (w *Writer) Timers(ctx context.Context, project string) (out []spec.Timer, err error) {
	rs, err := w.s.db.QueryContext(ctx, `SELECT name, epoch_us(every), fires_at, action, agent, last_fired_at
		FROM timers WHERE project = ? ORDER BY fires_at, name`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's timers: %w", project, err)
	}
	defer func() { err = errors.Join(err, rs.Close()) }()
	for rs.Next() {
		t := spec.Timer{Project: project}
		var every sql.NullInt64
		var agent sql.NullString
		var last sql.NullTime
		if serr := rs.Scan(&t.Name, &every, &t.FiresAt, &t.Action, &agent, &last); serr != nil {
			return nil, fmt.Errorf("read a timer of %s: %w", project, serr)
		}
		t.Every, t.Agent, t.LastFiredAt, t.FiresAt = time.Duration(every.Int64)*time.Microsecond, agent.String, timeOf(last), t.FiresAt.UTC()
		out = append(out, t)
	}
	return out, rs.Err()
}

// null is s as a column that may be NULL: "" is NULL.
func null(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// timeOf is a NULL-able time column as a time: NULL is the zero time.
func timeOf(t sql.NullTime) time.Time {
	if !t.Valid {
		return time.Time{}
	}
	return t.Time.UTC()
}
