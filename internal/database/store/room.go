//go:build cgo

package store

// What the machine's agents and jobs hold of the things it shares,
// machine_room, written by the machine database's one writer.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.MachineRoom = (*Writer)(nil)

// HoldRoom is spec.MachineRoom's, on machine_room. A holding the record
// would not keep is refused before the transaction, and one kept already
// with the same fleet and amount is left as it is.
func (w *Writer) HoldRoom(ctx context.Context, h spec.RoomHolding) error {
	if err := h.Check(); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO machine_room (machine, resource, holder, project, amount, since)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (machine, resource, holder) DO UPDATE SET
			project = excluded.project, amount = excluded.amount
			WHERE machine_room.project IS DISTINCT FROM excluded.project OR machine_room.amount <> excluded.amount`,
			h.Machine, h.Resource, h.Holder, null(h.Project), h.Amount, h.Since.UTC())
		if err != nil {
			return fmt.Errorf("hold %s's %s on %s: %w", h.Holder, h.Resource, h.Machine, refusedRow(err))
		}
		return nil
	})
}

// ReleaseRoom is spec.MachineRoom's: the one row goes.
func (w *Writer) ReleaseRoom(ctx context.Context, machine, resource, holder string) error {
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM machine_room WHERE machine = ? AND resource = ? AND holder = ?`,
			machine, resource, holder)
		if err != nil {
			return fmt.Errorf("release %s's %s on %s: %w", holder, resource, machine, err)
		}
		return nil
	})
}

// RoomHeld is spec.MachineRoom's, read from the database directly: what
// has committed.
func (w *Writer) RoomHeld(ctx context.Context, machine string) (out []spec.RoomHolding, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT resource, holder, project, amount, since FROM machine_room
		WHERE machine = ? ORDER BY since, resource, holder`, machine)
	if err != nil {
		return nil, fmt.Errorf("read what %s's room holds: %w", machine, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		h := spec.RoomHolding{Machine: machine}
		var project sql.NullString
		if err := rows.Scan(&h.Resource, &h.Holder, &project, &h.Amount, &h.Since); err != nil {
			return nil, fmt.Errorf("read what %s's room holds: %w", machine, err)
		}
		h.Project, h.Since = project.String, h.Since.UTC()
		out = append(out, h)
	}
	return out, rows.Err()
}
