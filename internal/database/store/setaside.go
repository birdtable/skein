//go:build cgo

package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// setAside ends all project still has to do, on any machine: its open queue
// rows are done, which keeps them, and the starts a Host holds are dropped.
// It answers what it ended, a held start with no open queue row of its agent
// as the start it is.
func (w *Writer) setAside(ctx context.Context, project string) ([]spec.Queued, error) {
	aside, err := w.Queued(ctx, project)
	if err != nil {
		return nil, err
	}
	err = w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		err := eachRow(ctx, tx, `SELECT machine, agent, since FROM host_queue WHERE project = ? ORDER BY since, agent`, project, func(scan func(...any) error) error {
			q := spec.Queued{Project: project, Action: spec.QueueStart, State: spec.QueueHeld}
			if err := scan(&q.Machine, &q.Agent, &q.CreatedAt); err != nil {
				return err
			}
			if !slices.ContainsFunc(aside, func(a spec.Queued) bool { return a.Agent == q.Agent }) {
				q.CreatedAt = q.CreatedAt.UTC()
				aside = append(aside, q)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if err := doneOpen(ctx, tx, project); err != nil {
			return err
		}
		return dropHeld(ctx, tx, project)
	})
	if err != nil {
		return nil, fmt.Errorf("set %s's queued work aside: %w", project, err)
	}
	return aside, nil
}
