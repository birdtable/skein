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

var (
	_ spec.MachineRoom  = (*Writer)(nil)
	_ spec.MachineSlots = (*Writer)(nil)
)

// HoldRoom is spec.MachineRoom's, on machine_room. A holding the record
// would not keep is refused before the transaction, and one kept already
// with the same fleet and amount is left as it is.
func (w *Writer) HoldRoom(ctx context.Context, h spec.RoomHolding) error {
	if err := h.CheckHeld(); err != nil {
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

// ReleaseRoom is spec.MachineRoom's: the one row goes, but a job slot's,
// which ShowSlots alone writes and removes.
func (w *Writer) ReleaseRoom(ctx context.Context, machine, resource, holder string) error {
	if err := spec.CheckReleased(resource); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM machine_room WHERE machine = ? AND resource = ? AND holder = ?`,
			machine, resource, holder)
		if err != nil {
			return fmt.Errorf("release %s's %s on %s: %w", holder, resource, machine, err)
		}
		return nil
	})
}

// roomColumns are machine_room's but its machine, in heldRow's order.
const roomColumns = `resource, holder, project, amount, since,
	queue, slot, job, agent, kind, priority, pid, command, read_since, unread`

// ShowSlots is spec.MachineSlots', in one transaction: it reads the job slot
// rows machine has, and writes and removes only what rows says otherwise.
func (w *Writer) ShowSlots(ctx context.Context, machine string, rows []spec.RoomHolding) error {
	if err := spec.CheckSlots(machine, rows); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		had, err := heldRows(tx.QueryContext(ctx, `SELECT `+roomColumns+` FROM machine_room
			WHERE machine = ? AND resource = ?`, machine, spec.RoomJobSlot))
		if err != nil {
			return fmt.Errorf("read %s's job slots: %w", machine, err)
		}
		was := map[string]spec.RoomHolding{}
		for _, h := range had {
			h.Machine = machine
			was[h.Holder] = h
		}
		for _, h := range rows {
			old, kept := was[h.Holder]
			delete(was, h.Holder)
			if kept && old.Same(h) {
				continue
			}
			if err := putSlot(ctx, tx, h); err != nil {
				return fmt.Errorf("write %s of %s's job slots: %w", h.Holder, machine, refusedRow(err))
			}
			mark(ctx, spec.Moved{Table: machineRoomName})
		}
		for holder := range was {
			if _, err := tx.ExecContext(ctx, `DELETE FROM machine_room WHERE machine = ? AND resource = ? AND holder = ?`,
				machine, spec.RoomJobSlot, holder); err != nil {
				return fmt.Errorf("remove %s of %s's job slots: %w", holder, machine, err)
			}
			mark(ctx, spec.Moved{Table: machineRoomName})
		}
		return nil
	})
}

// putSlot writes h's row whole, over the one it had.
func putSlot(ctx context.Context, tx *sql.Tx, h spec.RoomHolding) error {
	s := h.Slot
	var priority any
	if !h.OfQueue() {
		priority = s.Priority
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO machine_room (machine, `+roomColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (machine, resource, holder) DO UPDATE SET
		project = excluded.project, amount = excluded.amount, since = excluded.since, queue = excluded.queue,
		slot = excluded.slot, job = excluded.job, agent = excluded.agent, kind = excluded.kind,
		priority = excluded.priority, pid = excluded.pid, command = excluded.command,
		read_since = excluded.read_since, unread = excluded.unread`,
		h.Machine, h.Resource, h.Holder, null(h.Project), h.Amount, h.Since.UTC(),
		s.Queue, sql.NullInt64{Int64: int64(s.Number), Valid: s.Number != spec.SlotWaits}, null(s.Job), null(s.Agent), null(s.Kind),
		priority, sql.NullInt64{Int64: int64(s.PID), Valid: s.PID != 0}, null(s.Command),
		sql.NullTime{Time: s.ReadSince.UTC(), Valid: !s.ReadSince.IsZero()}, null(s.Unread))
	return err
}

// RoomHeld is spec.MachineRoom's, read from the database directly: what
// has committed.
func (w *Writer) RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error) {
	out, err := heldRows(w.s.db.QueryContext(ctx, `SELECT `+roomColumns+` FROM machine_room
		WHERE machine = ? ORDER BY since, resource, holder`, machine))
	if err != nil {
		return nil, fmt.Errorf("read what %s's room holds: %w", machine, err)
	}
	for i := range out {
		out[i].Machine = machine
	}
	return out, nil
}

// heldRows is each row of roomColumns, or why they could not be read.
func heldRows(rows *sql.Rows, failed error) (out []spec.RoomHolding, err error) {
	if failed != nil {
		return nil, failed
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var h spec.RoomHolding
		var project, queue, job, agent, kind, command, unread sql.NullString
		var slot, priority, pid sql.NullInt64
		var read sql.NullTime
		if err := rows.Scan(&h.Resource, &h.Holder, &project, &h.Amount, &h.Since,
			&queue, &slot, &job, &agent, &kind, &priority, &pid, &command, &read, &unread); err != nil {
			return nil, err
		}
		h.Project, h.Since = project.String, h.Since.UTC()
		if h.Resource == spec.RoomJobSlot {
			h.Slot = spec.RoomSlot{Queue: queue.String, Number: spec.SlotWaits, Job: job.String, Agent: agent.String,
				Kind: kind.String, Priority: int(priority.Int64), PID: int(pid.Int64), Command: command.String, Unread: unread.String}
			if slot.Valid {
				h.Slot.Number = int(slot.Int64)
			}
			if read.Valid {
				h.Slot.ReadSince = read.Time.UTC()
			}
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
