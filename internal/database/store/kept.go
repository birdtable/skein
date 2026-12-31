//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// CountSend is spec.SendLog's, on sends: the agent's rows outside the window
// are dropped, the receiver's are counted, and this send is added when under
// the limit, all in one transaction of the one writer.
func (w *Writer) CountSend(ctx context.Context, c spec.SendCount) (n int, err error) {
	if c.Project == "" || c.Agent == "" || c.To == "" || c.At.IsZero() || c.Window <= 0 {
		return 0, fmt.Errorf("a send names a project, an agent, a receiver, a time and a window: %+v", c)
	}
	at := c.At.UTC()
	var sent int
	err = w.queueAnswered(ctx, "", &sent, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sends WHERE project = ? AND agent = ? AND (sent_at <= ? OR sent_at > ?)`,
			c.Project, c.Agent, at.Add(-c.Window), at); err != nil {
			return fmt.Errorf("drop %s's old sends: %w", c.Agent, err)
		}
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sends WHERE project = ? AND agent = ? AND receiver = ?`,
			c.Project, c.Agent, c.To).Scan(&sent); err != nil {
			return fmt.Errorf("count %s's sends: %w", c.Agent, err)
		}
		if sent >= c.Limit {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sends (project, agent, receiver, sent_at) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, c.Project, c.Agent, c.To, at); err != nil {
			return fmt.Errorf("record %s's send: %w", c.Agent, err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return sent, nil
}

// PutWait is spec.WaitRecord's, on ci_waits.
func (w *Writer) PutWait(ctx context.Context, project string, wait spec.Wait) error {
	if project == "" {
		return errors.New("a wait names its fleet")
	}
	if err := wait.Check(); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO ci_waits (project, agent, repo, run, ref, since, until, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (project, agent, repo, run, ref) DO UPDATE SET
			since = excluded.since, until = excluded.until, created_at = excluded.created_at`,
			project, wait.Agent, wait.Repo, wait.Run, wait.Ref, wait.Since.UTC(), wait.Until.UTC(), nullTime(wait.Created))
		if err != nil {
			return fmt.Errorf("put %s's wait: %w", wait.Agent, err)
		}
		return nil
	})
}

// RemoveWait is spec.WaitRecord's.
func (w *Writer) RemoveWait(ctx context.Context, project string, wait spec.Wait) error {
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM ci_waits WHERE project = ? AND agent = ? AND repo = ? AND run = ? AND ref = ?`,
			project, wait.Agent, wait.Repo, wait.Run, wait.Ref)
		if err != nil {
			return fmt.Errorf("remove %s's wait: %w", wait.Agent, err)
		}
		return nil
	})
}

// Waits is spec.WaitRecord's, read from the database directly: what has
// committed.
func (w *Writer) Waits(ctx context.Context, project string) (out []spec.Wait, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT agent, repo, run, ref, since, until, created_at FROM ci_waits
		WHERE project = ? ORDER BY since, agent, repo, run, ref`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's waits: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var wait spec.Wait
		var created sql.NullTime
		if err := rows.Scan(&wait.Agent, &wait.Repo, &wait.Run, &wait.Ref, &wait.Since, &wait.Until, &created); err != nil {
			return nil, fmt.Errorf("read %s's waits: %w", project, err)
		}
		wait.Since, wait.Until = wait.Since.UTC(), wait.Until.UTC()
		if created.Valid {
			wait.Created = created.Time.UTC()
		}
		out = append(out, wait)
	}
	return out, rows.Err()
}
