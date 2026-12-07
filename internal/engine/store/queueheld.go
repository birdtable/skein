//go:build cgo

package store

// The Orchestrator's queue row of a start the Host holds: held, then done.

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.HeldQueue = (*Writer)(nil)

// HoldQueued is spec.HeldQueue's: agent's waiting start or wake in
// project's queue is held by the Host of machine, the machine its row
// names. A row in no other state is changed, and none is nil.
func (w *Writer) HoldQueued(ctx context.Context, project, agent, machine string) error {
	if project == "" {
		return errNoProject
	}
	if agent == "" || machine == "" {
		return fmt.Errorf("%w: a held start names its agent and the machine that holds it", spec.ErrRefusedRow)
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE queue SET state = 'held', machine = ?
			WHERE project = ? AND agent = ? AND action IN ('start', 'wake') AND state = 'waiting'`, machine, project, agent)
		if err != nil {
			return fmt.Errorf("hold %s's start in %s's queue: %w", agent, project, refusedRow(err))
		}
		return nil
	})
}

// DoneQueued is spec.HeldQueue's: agent's held start or wake in project's
// queue is done. A row in no other state is changed, and none is nil.
func (w *Writer) DoneQueued(ctx context.Context, project, agent string) error {
	if project == "" {
		return errNoProject
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE queue SET state = 'done'
			WHERE project = ? AND agent = ? AND state = 'held'`, project, agent)
		if err != nil {
			return fmt.Errorf("end %s's held start in %s's queue: %w", agent, project, refusedRow(err))
		}
		return nil
	})
}
