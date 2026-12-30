//go:build cgo

package store

// bindings, which session each agent of the fleet is: written by the
// fleet's one writer, a row in place of the one of its agent, and moved
// with an agent's rename.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.BindingRows = (*Writer)(nil)

// bindingColumns are the columns PutBinding writes and Binding reads, in
// one order.
const bindingColumns = `session_id, transcript, cwd, pid, pid_start, source, config, home, account, account_by, run_id, "at", step, in_turn`

// PutBinding is spec.BindingRows': b's row in place of its agent's. A
// binding with no fleet, agent, session or time is refused before the
// transaction.
func (w *Writer) PutBinding(ctx context.Context, b spec.Binding) error {
	if b.Project == "" || b.Agent == "" || b.SessionID == "" || b.At.IsZero() {
		return fmt.Errorf("%w: a binding names its fleet, agent, session and when it was bound: %+v", spec.ErrRefusedRow, b)
	}
	return w.queueTo(ctx, "bindings", func(ctx context.Context, tx *sql.Tx) error { return keepBinding(ctx, tx, b) })
}

// keepBinding puts b's row in tx in place of its agent's.
func keepBinding(ctx context.Context, tx *sql.Tx, b spec.Binding) error {
	var pid sql.NullInt64
	if b.PID != nil {
		pid = sql.NullInt64{Int64: int64(*b.PID), Valid: true}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO bindings (project, agent, `+bindingColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project, agent) DO UPDATE SET session_id = excluded.session_id, transcript = excluded.transcript,
		cwd = excluded.cwd, pid = excluded.pid, pid_start = excluded.pid_start, source = excluded.source,
		config = excluded.config, home = excluded.home, account = excluded.account, account_by = excluded.account_by,
		run_id = excluded.run_id, "at" = excluded."at", step = excluded.step, in_turn = excluded.in_turn`,
		b.Project, b.Agent, b.SessionID, null(b.Transcript), null(b.Cwd), pid, null(b.PIDStart), null(b.Source),
		null(b.Config), null(b.Home), null(b.Account), null(b.AccountBy), null(b.RunID), b.At.UTC(), b.Step, b.InTurn)
	if err != nil {
		return fmt.Errorf("keep %s's binding: %w", b.Agent, refusedRow(err))
	}
	return nil
}

// A StartBinder is what a session's start e makes of its agent's binding,
// old as it was read with err: the binding to keep, whether to keep it, and
// a note on what was kept, "" for none. The program hands it in
// (BindStarts), since its rules are the hook's (hooks.BindAtStart).
type StartBinder func(e spec.SpoolEvent, old spec.Binding, err error) (b spec.Binding, put bool, note string)

// BindStarts has each session's start this writer takes in keep its agent's
// binding as b says, in the transaction that writes its event.
func (w *Writer) BindStarts(b StartBinder) { w.starts.Store(&b) }

// eventKept is whether an event of id is in the events. Only a start asks:
// it writes the binding, which a start already kept must not write again; a
// stamp is not written where its row is kept, as the insert keeps the first
// row of an id.
func eventKept(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE id = ?`, id).Scan(&n)
	return n > 0, err
}

// stamped is e with the run, config and step of binding b, where b is
// e's session.
func stamped(e spec.SpoolEvent, b spec.Binding) spec.SpoolEvent {
	if b.SessionID != e.Session {
		return e
	}
	e.RunID, e.ConfigVer = b.RunID, b.Config
	if b.InTurn {
		e.Step = spec.StepID(e.Session, b.Step)
	}
	return e
}

// takeIn is a hook's event e as it is taken in, with its data's row fields:
// a session's start keeps its agent's binding as the StartBinder says, its
// run the binding's (a resume keeps its run) and its data saying what was
// kept; and an event its hook stamped with no run, config or step, as the
// hook's own process sends them, is stamped from the agent's binding where
// that is e's session, in the same transaction, so the hook made no second
// call to read it. A start already kept is taken in again unchanged, and so
// is an event that is no agent's; another event kept is stamped again and
// the insert keeps its first row.
func (w *Writer) takeIn(ctx context.Context, tx *sql.Tx, e spec.SpoolEvent, fields sql.NullString) (spec.SpoolEvent, sql.NullString, error) {
	starts := w.starts.Load()
	start := e.Kind == spec.SpoolSessionStart && starts != nil
	unstamped := e.Step == "" && e.RunID == "" && e.ConfigVer == ""
	if e.Src != sourceHook || e.Agent == "" || e.Session == "" || e.InstanceOf != "" || (!start && !unstamped) {
		return e, fields, nil
	}
	if start {
		if kept, err := eventKept(ctx, tx, e.ID); err != nil || kept {
			return e, fields, err
		}
	}
	old, err := bindingOf(ctx, tx, e.Project, e.Agent)
	if !start {
		if err == nil {
			e = stamped(e, old)
		}
		return e, fields, nil
	}
	b, put, note := (*starts)(e, old, err)
	if put {
		if err := keepBinding(ctx, tx, b); err != nil {
			return e, fields, err
		}
		e.RunID = b.RunID
	}
	if note == "" {
		return e, fields, nil
	}
	noted := e
	noted.Data = maps.Clone(e.Data)
	if noted.Data == nil {
		noted.Data = map[string]any{}
	}
	noted.Data["binding"] = note
	if f, err := eventFields(noted); err == nil {
		return noted, f, nil
	}
	return e, fields, nil
}

// Binding is spec.BindingRows', read from the database directly:
// spec.ErrNoBinding where the agent has none.
func (w *Writer) Binding(ctx context.Context, project, agent string) (spec.Binding, error) {
	return bindingOf(ctx, w.s.db, project, agent)
}

var _ spec.BindingLister = (*Writer)(nil)

// Bindings is spec.BindingLister's: every binding of project, read from the
// database in one query, ordered by agent. A row that cannot be read fails
// the list, so none is missing without saying so.
func (w *Writer) Bindings(ctx context.Context, project string) (out []spec.Binding, err error) {
	rows, err := w.s.db.QueryContext(ctx, bindingList, project)
	if err != nil {
		return nil, fmt.Errorf("list %s's bindings: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out = []spec.Binding{}
	for rows.Next() {
		var agent string
		b, err := scanBinding(rows, project, &agent)
		if err != nil {
			return nil, fmt.Errorf("list %s's bindings: %w", project, err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list %s's bindings: %w", project, err)
	}
	return out, nil
}

// bindingList is a fleet's bindings, read whole every time the fleet is read.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var bindingList = hot(`SELECT agent, ` + bindingColumns + ` FROM bindings WHERE project = ? ORDER BY agent`)

// bindingRead is an agent's binding, read for it every time the fleet is read.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var bindingRead = hot(`SELECT ` + bindingColumns + ` FROM bindings WHERE project = ? AND agent = ?`)

// bindingOf is project's agent's binding in q.
func bindingOf(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, project, agent string,
) (spec.Binding, error) {
	b, err := scanBinding(q.QueryRowContext(ctx, bindingRead, project, agent), project, nil)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return spec.Binding{}, spec.ErrNoBinding
	case err != nil:
		return spec.Binding{}, fmt.Errorf("read %s's binding: %w", agent, err)
	}
	b.Agent = agent
	return b, nil
}

// scanBinding is the binding of project in row's bindingColumns, after its
// agent where agent is not nil: a list's rows name theirs, and one agent's
// read knows it.
func scanBinding(row interface{ Scan(dest ...any) error }, project string, agent *string) (spec.Binding, error) {
	b := spec.Binding{Schema: 2, Project: project}
	var transcript, cwd, pidStart, source, config, home, account, accountBy, run sql.NullString
	var pid sql.NullInt64
	dest := []any{&b.SessionID, &transcript, &cwd, &pid, &pidStart, &source, &config, &home, &account, &accountBy, &run, &b.At, &b.Step, &b.InTurn}
	if agent != nil {
		dest = append([]any{agent}, dest...)
	}
	if err := row.Scan(dest...); err != nil {
		return spec.Binding{}, err
	}
	if agent != nil {
		b.Agent = *agent
	}
	b.Transcript, b.Cwd, b.PIDStart, b.Source, b.Config = transcript.String, cwd.String, pidStart.String, source.String, config.String
	b.Home, b.Account, b.AccountBy, b.RunID, b.At = home.String, account.String, accountBy.String, run.String, b.At.UTC()
	if pid.Valid {
		n := int(pid.Int64)
		b.PID = &n
	}
	return b, nil
}

// MoveBinding is spec.BindingRows': from's row becomes to's, in one
// transaction. A from with no row is nothing to do; a to with one is
// refused, and nothing moves.
func (w *Writer) MoveBinding(ctx context.Context, project, from, to string) error {
	if project == "" || from == "" || to == "" {
		return fmt.Errorf("%w: a binding's move names its fleet and both agents", spec.ErrRefusedRow)
	}
	return w.queueTo(ctx, "bindings", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := bindingOf(ctx, tx, project, to); err == nil {
			return fmt.Errorf("%w: %s has a binding already", spec.ErrRefusedRow, to)
		} else if !errors.Is(err, spec.ErrNoBinding) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE bindings SET agent = ? WHERE project = ? AND agent = ?`, to, project, from); err != nil {
			return fmt.Errorf("move %s's binding to %s: %w", from, to, refusedRow(err))
		}
		return nil
	})
}
