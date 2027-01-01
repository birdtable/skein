//go:build cgo

package store

// The starts the Host holds, host_queue, written by the fleet's one writer.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.HostQueue = (*Writer)(nil)

// HoldStart is spec.HostQueue's, on host_queue. A start that names no
// project, machine, agent, reason or time, or waits for nothing the record
// knows, is refused before the transaction.
func (w *Writer) HoldStart(ctx context.Context, q spec.HostQueued) error {
	switch {
	case q.Project == "":
		return errNoProject
	case q.Machine == "" || q.Agent == "" || q.Reason == "" || q.Since.IsZero():
		return fmt.Errorf("%w: a held start names its machine, its agent, why it waits and since when: %+v", spec.ErrRefusedRow, q)
	case q.WaitsFor != spec.WaitsForPlace && q.WaitsFor != spec.WaitsForMemory && q.WaitsFor != spec.WaitsForLogin:
		return fmt.Errorf("%w: a held start waits for a place, memory or a login, not %q", spec.ErrRefusedRow, q.WaitsFor)
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO host_queue (project, machine, agent, waits_for, reason, since)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (project, machine, agent) DO UPDATE SET
			waits_for = excluded.waits_for, reason = excluded.reason`,
			q.Project, q.Machine, q.Agent, q.WaitsFor, q.Reason, q.Since.UTC())
		if err != nil {
			return fmt.Errorf("hold %s's start: %w", q.Agent, err)
		}
		return nil
	})
}

// startsHeld is a fleet's held starts on a machine, read whole.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var startsHeld = hot(`SELECT agent, waits_for, reason, since FROM host_queue
	WHERE project = ? AND machine = ? ORDER BY since, agent`)

// HeldStarts is spec.HostQueue's, read from the database directly: what has
// committed.
func (w *Writer) HeldStarts(ctx context.Context, project, machine string) (out []spec.HostQueued, err error) {
	rows, err := w.s.db.QueryContext(ctx, startsHeld, project, machine)
	if err != nil {
		return nil, fmt.Errorf("read %s's held starts on %s: %w", project, machine, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		q := spec.HostQueued{Project: project, Machine: machine}
		if err := rows.Scan(&q.Agent, &q.WaitsFor, &q.Reason, &q.Since); err != nil {
			return nil, fmt.Errorf("read %s's held starts on %s: %w", project, machine, err)
		}
		q.Since = q.Since.UTC()
		out = append(out, q)
	}
	return out, rows.Err()
}

// DropStart is spec.HostQueue's: the one row goes.
func (w *Writer) DropStart(ctx context.Context, project, machine, agent string) error {
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM host_queue WHERE project = ? AND machine = ? AND agent = ?`, project, machine, agent)
		if err != nil {
			return fmt.Errorf("drop %s's held start: %w", agent, err)
		}
		return nil
	})
}

// dropHeld drops every start of project held, on any machine.
func dropHeld(ctx context.Context, tx *sql.Tx, project string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM host_queue WHERE project = ?`, project)
	return err
}
