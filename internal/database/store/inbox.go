//go:build cgo

package store

// The Host's inbox: the notes it holds for the agents on its machine until
// their sessions take them, written by the fleet's one writer. A note taken
// or dropped keeps its row, marked, so its text stays on the record.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// inboxTable is the table a note held, handed or dropped moves.
const inboxTable = spec.MovedInbox

var _ spec.InboxRows = (*Writer)(nil)

// HoldNote is spec.InboxRows', as KeepNote.
func (w *Writer) HoldNote(ctx context.Context, n spec.HeldNote) error {
	_, err := w.KeepNote(ctx, n)
	return err
}

// KeepNote writes n's row at the agent's next mark, the greatest of its last
// plus one and the writer's clock in microseconds, so a mark never comes
// round again once every note is dropped; a note of an id held already is
// done, and changes nothing. Where n decides an ask its answer goes in with
// it, or the one the ask has is told. A note with no fleet, machine, agent,
// id or time is refused before the transaction.
func (w *Writer) KeepNote(ctx context.Context, n spec.HeldNote) (kept spec.NoteKept, err error) {
	if n.Project == "" || n.Machine == "" || n.Agent == "" || n.ID == "" || n.At.IsZero() {
		return kept, fmt.Errorf("%w: a held note names its fleet, machine, agent, id and when it was sent: %+v", spec.ErrRefusedRow, n)
	}
	var stands *spec.AskAnswer
	err = w.queueTo(ctx, inboxTable, func(ctx context.Context, tx *sql.Tx) error {
		stands = nil // a write is run again where its batch failed
		var last int64
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(seq), 0) FROM inbox WHERE project = ? AND machine = ? AND agent = ?`,
			n.Project, n.Machine, n.Agent).Scan(&last); err != nil {
			return fmt.Errorf("the mark of %s's inbox: %w", n.Agent, err)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO inbox (project, machine, agent, id, from_agent, "text", quiet, ticket, seen, hold, seq, "at", handed_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			n.Project, n.Machine, n.Agent, n.ID, n.From, n.Text, n.Quiet, null(n.Ticket), null(n.Seen), null(n.Hold),
			max(last+1, time.Now().UnixMicro()), n.At.UTC(), nullTime(n.Handed))
		if err != nil {
			return fmt.Errorf("hold %s for %s: %w", n.ID, n.Agent, refusedRow(err))
		}
		held, err := res.RowsAffected()
		if err != nil || held == 0 {
			return err
		}
		mark(ctx, spec.Moved{Table: inboxTable, Agent: n.Agent})
		if n.Decides == "" {
			return nil
		}
		stands, err = putAnswer(ctx, tx, n)
		return err
	})
	if err != nil {
		return kept, err
	}
	return spec.NoteKept{Stands: stands}, nil
}

// heldNotes is an agent's notes not taken or dropped, read for it every
// time the fleet is read.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var heldNotes = hot(`SELECT id, from_agent, "text", quiet, ticket, seen, hold, seq, "at", handed_at FROM inbox
		WHERE project = ? AND machine = ? AND agent = ? AND taken_at IS NULL ORDER BY seq`)

// HeldNotes is spec.InboxRows', read from the database directly, by mark,
// leaving out the notes taken or dropped.
func (w *Writer) HeldNotes(ctx context.Context, project, machine, agent string) ([]spec.HeldNote, error) {
	out, err := w.readNotes(ctx, project, machine, heldNotes, agent)
	if err != nil {
		return nil, fmt.Errorf("read %s's inbox: %w", agent, err)
	}
	return out, nil
}

var _ spec.InboxFleetRows = (*Writer)(nil)

// fleetNotes is every agent's notes not taken or dropped, read once for
// each read of the fleet.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var fleetNotes = hot(`SELECT agent, id, from_agent, "text", quiet, ticket, seen, hold, seq, "at", handed_at FROM inbox
		WHERE project = ? AND machine = ? AND taken_at IS NULL ORDER BY agent, seq`)

// FleetHeldNotes is spec.InboxFleetRows': every agent's held notes of the
// fleet in one query, by agent and then by mark.
func (w *Writer) FleetHeldNotes(ctx context.Context, project, machine string) ([]spec.HeldNote, error) {
	out, err := w.readNotes(ctx, project, machine, fleetNotes, "")
	if err != nil {
		return nil, fmt.Errorf("read %s's inboxes: %w", project, err)
	}
	return out, nil
}

// readNotes is the notes query reads of project's machine: one agent's
// where agent is given, each row naming its own where it is "".
func (w *Writer) readNotes(ctx context.Context, project, machine, query, agent string) (out []spec.HeldNote, err error) {
	args := []any{project, machine}
	if agent != "" {
		args = append(args, agent)
	}
	rows, err := w.s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		n := spec.HeldNote{Project: project, Machine: machine, Agent: agent}
		var ticket, seen, hold sql.NullString
		var handed sql.NullTime
		dest := []any{&n.ID, &n.From, &n.Text, &n.Quiet, &ticket, &seen, &hold, &n.Seq, &n.At, &handed}
		if agent == "" {
			dest = append([]any{&n.Agent}, dest...)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		n.Ticket, n.Seen, n.Hold, n.At = ticket.String, seen.String, hold.String, n.At.UTC()
		if handed.Valid {
			n.Handed = handed.Time.UTC()
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// HandNotes is spec.InboxRows': each of ids held for agent is marked handed
// out at at, unless it was before.
func (w *Writer) HandNotes(ctx context.Context, project, machine, agent string, ids []string, at time.Time) error {
	if at.IsZero() {
		return fmt.Errorf("%w: notes are handed out at a time", spec.ErrRefusedRow)
	}
	return w.eachNote(ctx, ids, "hand", `UPDATE inbox SET handed_at = coalesce(handed_at, ?) WHERE project = ? AND machine = ? AND agent = ? AND id = ?`,
		at.UTC(), project, machine, agent)
}

// dropNote marks one note still held taken, or dropped for a reason.
const dropNote = `UPDATE inbox SET taken_at = ?, dropped_why = ?
	WHERE project = ? AND machine = ? AND agent = ? AND id = ? AND taken_at IS NULL`

// letNoteGo marks n as l says, where it is still held.
func letNoteGo(ctx context.Context, tx *sql.Tx, n spec.HeldNote, l spec.LetGo) error {
	if _, err := tx.ExecContext(ctx, dropNote, l.At.UTC(), null(l.Why), n.Project, n.Machine, n.Agent, n.ID); err != nil {
		return fmt.Errorf("let %s of %s go: %w", n.ID, n.Agent, err)
	}
	return nil
}

// carryNote writes n, of another database of its fleet, as it stands there,
// its mark kept. Where its row is here, only when it was handed out is new.
func carryNote(ctx context.Context, tx *sql.Tx, n spec.HeldNote) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO inbox (project, machine, agent, id, from_agent, "text", quiet, ticket, seen, hold, seq, "at", handed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project, machine, agent, id) DO UPDATE SET handed_at = excluded.handed_at`,
		n.Project, n.Machine, n.Agent, n.ID, n.From, n.Text, n.Quiet, null(n.Ticket), null(n.Seen), null(n.Hold), n.Seq, n.At.UTC(), nullTime(n.Handed))
	if err != nil {
		return fmt.Errorf("carry %s for %s: %w", n.ID, n.Agent, refusedRow(err))
	}
	return nil
}

// DropNotes is spec.InboxRows': each of l's notes still held for agent is
// marked taken at l.At, and dropped for l.Why where it is given. Its row
// stays, text and all; a note marked before keeps its first mark.
func (w *Writer) DropNotes(ctx context.Context, project, machine, agent string, l spec.LetGo) error {
	if l.At.IsZero() {
		return fmt.Errorf("%w: notes are taken or dropped at a time", spec.ErrRefusedRow)
	}
	return w.eachNote(ctx, l.IDs, "drop", dropNote,
		l.At.UTC(), null(l.Why), project, machine, agent)
}

// eachNote runs query once for each of ids, in one transaction, the id its
// last argument after args.
func (w *Writer) eachNote(ctx context.Context, ids []string, what, query string, args ...any) error {
	if len(ids) == 0 {
		return nil
	}
	return w.queueTo(ctx, inboxTable, func(ctx context.Context, tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, query, append(slices.Clip(args), id)...); err != nil {
				return fmt.Errorf("%s the note %s: %w", what, id, err)
			}
		}
		return nil
	})
}
