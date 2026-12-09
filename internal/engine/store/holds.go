//go:build cgo

package store

// holds, why an agent is held down: a person's stop, an idle stand-down or a
// park. Written by the fleet's one writer, so two stops at once each see
// the holds the other wrote, and neither writes over the other's agent.

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.HoldRows = (*Writer)(nil)

// Holds is spec.HoldRows', read from the database directly.
func (w *Writer) Holds(ctx context.Context, project string) ([]spec.StopHold, error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT agent, held_by, "at", reason, made_for FROM holds WHERE project = ? ORDER BY agent`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's holds: %w", project, err)
	}
	defer rows.Close() //nolint:errcheck // a read
	var out []spec.StopHold
	for rows.Next() {
		h := spec.StopHold{Project: project}
		var reason, forWhom sql.NullString
		if err := rows.Scan(&h.Agent, &h.By, &h.At, &reason, &forWhom); err != nil {
			return nil, fmt.Errorf("read %s's holds: %w", project, err)
		}
		h.Reason, h.For, h.At = reason.String, forWhom.String, h.At.UTC()
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read %s's holds: %w", project, err)
	}
	return out, nil
}

// PutHolds is spec.HoldRows': each of holds in place of its agent's row, an
// agent a person's stop holds left as it is unless overStops. A hold with no
// fleet, agent, holder or time is refused before the transaction.
func (w *Writer) PutHolds(ctx context.Context, holds []spec.StopHold, overStops bool) error {
	for _, h := range holds {
		if h.Project == "" || h.Agent == "" || h.By == "" || h.At.IsZero() {
			return fmt.Errorf("%w: a hold names its fleet, agent, holder and when it was held: %+v", spec.ErrRefusedRow, h)
		}
	}
	return w.queueTo(ctx, "holds", func(ctx context.Context, tx *sql.Tx) error {
		for _, h := range holds {
			if !overStops {
				var persons int
				if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM holds WHERE project = ? AND agent = ? AND reason IS NULL`, h.Project, h.Agent).Scan(&persons); err != nil {
					return fmt.Errorf("read %s's hold: %w", h.Agent, err)
				}
				if persons > 0 {
					continue
				}
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO holds (project, agent, held_by, "at", reason, made_for) VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT (project, agent) DO UPDATE SET held_by = excluded.held_by, "at" = excluded."at",
				reason = excluded.reason, made_for = excluded.made_for`,
				h.Project, h.Agent, h.By, h.At.UTC(), null(h.Reason), null(h.For))
			if err != nil {
				return fmt.Errorf("hold %s: %w", h.Agent, refusedRow(err))
			}
		}
		return nil
	})
}

// ReleaseHolds is spec.HoldRows': the rows scope picks, out, and the agents
// they held returned, sorted.
func (w *Writer) ReleaseHolds(ctx context.Context, project string, agents []string, scope string) ([]string, error) {
	var where string
	args := []any{project}
	switch scope {
	case spec.ReleasePersons:
		where = ` AND reason IS NULL`
	case spec.ReleaseNamed, spec.ReleaseWaking:
		if len(agents) == 0 {
			return nil, nil
		}
		where = ` AND agent IN (` + strings.TrimSuffix(strings.Repeat("?, ", len(agents)), ", ") + `)`
		for _, a := range agents {
			args = append(args, a)
		}
		if scope == spec.ReleaseWaking {
			where += ` AND reason IS NOT NULL`
		}
	default:
		return nil, fmt.Errorf("%w: a release has the scope named, persons or waking, not %q", spec.ErrRefusedRow, scope)
	}
	var out []string
	err := w.queueTo(ctx, "holds", func(ctx context.Context, tx *sql.Tx) error {
		out = nil
		rows, err := tx.QueryContext(ctx, `DELETE FROM holds WHERE project = ?`+where+` RETURNING agent`, args...) //nolint:gosec // where is built above from fixed clauses, every value an argument
		if err != nil {
			return fmt.Errorf("release %s's holds: %w", project, err)
		}
		defer rows.Close() //nolint:errcheck // the delete is done by the time it is read
		for rows.Next() {
			var a string
			if err := rows.Scan(&a); err != nil {
				return fmt.Errorf("release %s's holds: %w", project, err)
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(out)
	return out, nil
}
