//go:build cgo

package store

// What a fleet keeps of the link between its Orchestrator and its Hosts,
// written by the fleet's one writer: fleet_hosts, deliveries and the outbox.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var (
	_ spec.FleetHosts  = (*Writer)(nil)
	_ spec.Deliveries  = (*Writer)(nil)
	_ spec.Outbox      = (*Writer)(nil)
	_ spec.OutboxDrain = (*Writer)(nil)
)

// PutFleetHost is spec.FleetHosts', on fleet_hosts. A host the record
// would not keep is refused before the transaction.
func (w *Writer) PutFleetHost(ctx context.Context, h spec.FleetHost) error {
	if err := h.Check(); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO fleet_hosts
			(project, machine, role, skein_version, protocol_version, link, last_seen_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			h.Project, h.Machine, h.Role, h.SkeinVersion, h.Protocol, h.Link, h.LastSeen.UTC())
		if err != nil {
			return fmt.Errorf("record %s as a host of %s: %w", h.Machine, h.Project, refusedRow(err))
		}
		return nil
	})
}

// FleetHosts is spec.FleetHosts', read from the database directly: what
// has committed.
func (w *Writer) FleetHosts(ctx context.Context, project string) (out []spec.FleetHost, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT machine, role, skein_version, protocol_version, link, last_seen_at
		FROM fleet_hosts WHERE project = ? ORDER BY machine`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's hosts: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		h := spec.FleetHost{Project: project}
		if err := rows.Scan(&h.Machine, &h.Role, &h.SkeinVersion, &h.Protocol, &h.Link, &h.LastSeen); err != nil {
			return nil, fmt.Errorf("read %s's hosts: %w", project, err)
		}
		h.LastSeen = h.LastSeen.UTC()
		out = append(out, h)
	}
	return out, rows.Err()
}

// PutDelivery is spec.Deliveries', on deliveries. A route the record would
// not keep is refused before the transaction.
func (w *Writer) PutDelivery(ctx context.Context, d spec.MessageRoute) error {
	if err := d.Check(); err != nil {
		return err
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO deliveries
			(project, action_id, to_agent, to_machine, state, attempts, next_try_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			d.Project, d.ActionID, d.ToAgent, null(d.ToMachine), d.State, d.Attempts, nullTime(d.NextTry))
		if err != nil {
			return fmt.Errorf("route %s to %s: %w", d.ActionID, d.ToAgent, refusedRow(err))
		}
		return nil
	})
}

// Undelivered is spec.Deliveries', read from the database directly.
func (w *Writer) Undelivered(ctx context.Context, project string) (out []spec.MessageRoute, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT action_id, to_agent, to_machine, state, attempts, next_try_at
		FROM deliveries WHERE project = ? AND state <> 'delivered'
		ORDER BY next_try_at NULLS FIRST, action_id, to_agent`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's deliveries: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		d := spec.MessageRoute{Project: project}
		var machine sql.NullString
		var next sql.NullTime
		if err := rows.Scan(&d.ActionID, &d.ToAgent, &machine, &d.State, &d.Attempts, &next); err != nil {
			return nil, fmt.Errorf("read %s's deliveries: %w", project, err)
		}
		d.ToMachine, d.NextTry = machine.String, timeOf(next)
		out = append(out, d)
	}
	return out, rows.Err()
}

// HoldMessage is spec.Outbox's: m waits in its fleet's outbox for the
// Orchestrator, for its receiver on machine. A message held already keeps
// its row.
func (w *Writer) HoldMessage(ctx context.Context, m spec.HostMessage, machine string) error {
	switch {
	case m.Project == "":
		return errNoProject
	case m.ID == "" || machine == "" || m.From == "" || m.To == "" || m.At.IsZero():
		return fmt.Errorf("%w: a held message names its id, its machine, who sent it, to whom and when: %s", spec.ErrRefusedRow, m.ID)
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO outbox (project, id, machine, from_agent, to_agent, "text", thread, ticket, "at")
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (project, id) DO NOTHING`,
			m.Project, m.ID, machine, m.From, m.To, m.Text, null(m.Thread), null(m.Ticket), m.At.UTC())
		if err != nil {
			return fmt.Errorf("hold %s for %s: %w", m.ID, m.To, refusedRow(err))
		}
		return nil
	})
}

// HeldMessages is spec.OutboxDrain's, read from the database directly.
func (w *Writer) HeldMessages(ctx context.Context, project string) (out []spec.OutboxMessage, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT id, machine, from_agent, to_agent, "text", thread, ticket, "at"
		FROM outbox WHERE project = ? ORDER BY "at", id`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's outbox: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m spec.OutboxMessage
		m.Project = project
		var thread, ticket sql.NullString
		if err := rows.Scan(&m.ID, &m.ToMachine, &m.From, &m.To, &m.Text, &thread, &ticket, &m.At); err != nil {
			return nil, fmt.Errorf("read %s's outbox: %w", project, err)
		}
		m.Thread, m.Ticket, m.At = thread.String, ticket.String, m.At.UTC()
		out = append(out, m)
	}
	return out, rows.Err()
}

// SentMessage is spec.OutboxDrain's: the one row goes.
func (w *Writer) SentMessage(ctx context.Context, project, id string) error {
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM outbox WHERE project = ? AND id = ?`, project, id); err != nil {
			return fmt.Errorf("drop %s from %s's outbox: %w", id, project, err)
		}
		return nil
	})
}
