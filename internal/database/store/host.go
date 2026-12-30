//go:build cgo

package store

// The Host's own rows in a fleet's database (HOST-8): its timers,
// host_timers, and the messages it took, each written by the one writer.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	_ spec.HostTimers   = (*Writer)(nil)
	_ spec.HostMessages = (*Writer)(nil)
)

// PutHostTimer is spec.HostTimers', on host_timers: t is written over the
// row of its project, machine, agent, kind and ref. A timer that names no
// project, machine, agent or due time, or a kind the record does not
// know, is refused before the transaction.
func (w *Writer) PutHostTimer(ctx context.Context, t spec.HostTimer) error {
	switch {
	case t.Project == "":
		return errNoProject
	case t.Machine == "" || t.Agent == "" || t.FiresAt.IsZero() || t.SetAt.IsZero() || t.Attempts < 0:
		return fmt.Errorf("%w: a Host's timer names its machine, its agent, when it is due and when it was set: %+v", spec.ErrRefusedRow, t)
	case !slices.Contains(spec.TimerKinds(), t.Kind):
		return fmt.Errorf("%w: %q is no kind of a Host's timer", spec.ErrRefusedRow, t.Kind)
	}
	return w.queueTo(ctx, spec.MovedHostTimers, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO host_timers (project, machine, agent, kind, ref, fires_at, set_at, attempts)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (project, machine, agent, kind, ref) DO UPDATE SET
			fires_at = excluded.fires_at, set_at = excluded.set_at, attempts = excluded.attempts`,
			t.Project, t.Machine, t.Agent, t.Kind, t.Ref, t.FiresAt.UTC(), t.SetAt.UTC(), t.Attempts)
		if err != nil {
			return fmt.Errorf("put %s's %s timer: %w", t.Agent, t.Kind, err)
		}
		return nil
	})
}

// HostTimers is spec.HostTimers', read from the database directly: what
// has committed, the first due first.
func (w *Writer) HostTimers(ctx context.Context, project, machine string) (out []spec.HostTimer, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT agent, kind, ref, fires_at, set_at, attempts FROM host_timers
		WHERE project = ? AND machine = ? ORDER BY fires_at, agent, kind, ref`, project, machine)
	if err != nil {
		return nil, fmt.Errorf("read %s's timers on %s: %w", project, machine, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		t := spec.HostTimer{Project: project, Machine: machine}
		if err := rows.Scan(&t.Agent, &t.Kind, &t.Ref, &t.FiresAt, &t.SetAt, &t.Attempts); err != nil {
			return nil, fmt.Errorf("read %s's timers on %s: %w", project, machine, err)
		}
		t.FiresAt, t.SetAt = t.FiresAt.UTC(), t.SetAt.UTC()
		out = append(out, t)
	}
	return out, rows.Err()
}

// DropHostTimer is spec.HostTimers': the one row goes, and a timer that is
// not there is no error.
func (w *Writer) DropHostTimer(ctx context.Context, project, machine, agent, kind, ref string) error {
	return w.queueTo(ctx, spec.MovedHostTimers, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM host_timers WHERE project = ? AND machine = ? AND agent = ? AND kind = ? AND ref = ?`,
			project, machine, agent, kind, ref)
		if err != nil {
			return fmt.Errorf("drop %s's %s timer: %w", agent, kind, err)
		}
		return nil
	})
}

// messageNative is what a messages row keeps of a message the Host took
// beyond its columns: who it was from and to, on which machine, when it
// was taken, and why it waits where it does.
type messageNative struct {
	From    string `json:"from"`
	ToName  string `json:"to_name"`
	Machine string `json:"machine"`
	At      string `json:"at"`
	Held    string `json:"held,omitempty"`
}

// PutMessage is spec.HostMessages', on messages, found by its action_id:
// m's row, or a repeat of it, which may set delivered_at and held and never
// clears delivered_at. A session, a delivery or a thread m left unread is
// NULL, never "" or 0. A message with no id, project, receiver or time is
// refused before the transaction.
func (w *Writer) PutMessage(ctx context.Context, m spec.HostMessage) error {
	switch {
	case m.Project == "":
		return errNoProject
	case m.ID == "" || m.To == "" || m.At.IsZero():
		return fmt.Errorf("%w: a message names its id, its receiver and when it was taken: %+v", spec.ErrRefusedRow, m)
	}
	native, err := json.Marshal(messageNative{From: m.From, ToName: m.To, Machine: m.Machine, At: m.At.UTC().Format(time.RFC3339Nano), Held: m.Held})
	if err != nil {
		return fmt.Errorf("the message %s: %w", m.ID, err)
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO messages (action_id, to_session_id, delivered_at, bytes, held, thread, native)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (action_id) DO UPDATE SET
			to_session_id = coalesce(excluded.to_session_id, to_session_id),
			delivered_at = coalesce(delivered_at, excluded.delivered_at),
			held = excluded.held AND delivered_at IS NULL AND excluded.delivered_at IS NULL,
			native = excluded.native`,
			m.ID, null(m.Session), nullTime(m.Delivered), len(m.Text), m.Held != "" && m.Delivered.IsZero(), null(m.Thread), string(native))
		if err != nil {
			return fmt.Errorf("put the message %s: %w", m.ID, err)
		}
		return nil
	})
}
