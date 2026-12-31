//go:build cgo

package store

// holds, why an agent is held down: a person's stop, an idle stand-down or a
// park. Written by the fleet's one writer, so two stops at once each see
// the holds the other wrote, and neither writes over the other's agent.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.HoldRows = (*Writer)(nil)

// Holds is spec.HoldRows', read from the database directly.
func (w *Writer) Holds(ctx context.Context, project string) ([]spec.StopHold, error) {
	return readHolds(ctx, w.s.db, project)
}

// holdList is a fleet's holds, read whole.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var holdList = hot(`SELECT agent, held_by, "at", reason, made_for FROM holds WHERE project = ? ORDER BY agent`)

// readHolds are project's holds in db, sorted by agent.
func readHolds(ctx context.Context, db *sql.DB, project string) ([]spec.StopHold, error) {
	rows, err := db.QueryContext(ctx, holdList, project)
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

// PutHolds is spec.HoldRows', as KeepHolds.
func (w *Writer) PutHolds(ctx context.Context, holds []spec.StopHold, overStops bool) error {
	_, err := w.KeepHolds(ctx, holds, overStops)
	return err
}

// KeepHolds writes each of holds in place of its agent's row. Unless
// overStops, an agent a person's stop holds is left as it is, and those stops
// are returned. A hold with no fleet, agent, holder or time is refused before
// the transaction.
func (w *Writer) KeepHolds(ctx context.Context, holds []spec.StopHold, overStops bool) (stops []spec.StopHold, err error) {
	if err := wholeHolds(holds); err != nil {
		return nil, err
	}
	err = w.queueTo(ctx, spec.MovedHolds, func(ctx context.Context, tx *sql.Tx) error {
		stops = nil // a write is run again where its batch failed
		for _, h := range holds {
			if !overStops {
				stop, held, err := personsStop(ctx, tx, h.Project, h.Agent)
				if err != nil {
					return err
				}
				if held {
					stops = append(stops, stop)
					continue
				}
			}
			if err := putHold(ctx, tx, h); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return stops, nil
}

// wholeHolds is nil where each of holds names its fleet, agent, holder and
// time, and otherwise the refusal of the first that does not.
func wholeHolds(holds []spec.StopHold) error {
	for _, h := range holds {
		if h.Project == "" || h.Agent == "" || h.By == "" || h.At.IsZero() {
			return fmt.Errorf("%w: a hold names its fleet, agent, holder and when it was held: %+v", spec.ErrRefusedRow, h)
		}
	}
	return nil
}

// putHold writes h in place of its agent's row.
func putHold(ctx context.Context, tx *sql.Tx, h spec.StopHold) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO holds (project, agent, held_by, "at", reason, made_for) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (project, agent) DO UPDATE SET held_by = excluded.held_by, "at" = excluded."at",
		reason = excluded.reason, made_for = excluded.made_for`,
		h.Project, h.Agent, h.By, h.At.UTC(), null(h.Reason), null(h.For))
	if err != nil {
		return fmt.Errorf("hold %s: %w", h.Agent, refusedRow(err))
	}
	return nil
}

// personsStop is the person's stop that holds project's agent, and whether
// one does.
func personsStop(ctx context.Context, tx *sql.Tx, project, agent string) (spec.StopHold, bool, error) {
	h := spec.StopHold{Project: project, Agent: agent}
	var forWhom sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT held_by, "at", made_for FROM holds WHERE project = ? AND agent = ? AND reason IS NULL`,
		project, agent).Scan(&h.By, &h.At, &forWhom)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return spec.StopHold{}, false, nil
	case err != nil:
		return spec.StopHold{}, false, fmt.Errorf("read %s's hold: %w", agent, err)
	}
	h.At, h.For = h.At.UTC(), forWhom.String
	return h, true, nil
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
	err := w.queueAnswered(ctx, spec.MovedHolds, &out, func(ctx context.Context, tx *sql.Tx) error {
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
