//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/agentmarks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// PutAgentState is the round's sight of an agent, a: its row whole, as of
// the later of a's Since and Seen. It writes the row the agent's marks then
// say (kernel/agentmarks), a itself where nothing later was told of the agent.
// A row with no project, agent, machine or launcher, a state the record
// does not list, or no Since or Seen is refused before the transaction.
func (w *Writer) PutAgentState(ctx context.Context, a spec.AgentState) error {
	if err := checkAgentState(a); err != nil {
		return err
	}
	return w.changeState(ctx, a.Project, a.Agent, agentmarks.Sight(a))
}

// PutAgentRound is spec.RoundRows': each row of r.Rows as PutAgentState
// writes it, and each of r.Seen as a sign of life, in one transaction.
func (w *Writer) PutAgentRound(ctx context.Context, r spec.AgentRound) error {
	var (
		moves   []agentMove
		refused []error
	)
	add := func(a spec.AgentState, sign bool) {
		a.Project, a.Machine = r.Project, r.Machine
		if err := checkAgentState(a); err != nil {
			refused = append(refused, fmt.Errorf("%w: %w", spec.ErrRefusedRow, err))
			return
		}
		m := agentMove{project: a.Project, agent: a.Agent, mark: agentmarks.Sight(a)}
		if sign {
			m.sign = &a
		}
		moves = append(moves, m)
	}
	for _, a := range r.Rows {
		add(a, false)
	}
	for _, a := range r.Seen {
		add(a, true)
	}
	err := w.changing(ctx, moves, func(states []spec.AgentStateChange, told func(error)) error {
		if len(states) == 0 {
			told(nil)
			return nil
		}
		return w.queueTold(ctx, agentStateTable, changingStates(states, nil), told)
	})
	return errors.Join(append(refused, err)...)
}

// putStateRow writes a as its project and agent's agent_state row in tx,
// replacing the one held.
func putStateRow(ctx context.Context, tx *sql.Tx, a spec.AgentState) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO agent_state
		(project, agent, machine, state, session_id, launcher, since, seen_at, wake_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project, agent) DO UPDATE SET
		machine = excluded.machine, state = excluded.state, session_id = excluded.session_id,
		launcher = excluded.launcher, since = excluded.since, seen_at = excluded.seen_at,
		wake_at = excluded.wake_at`,
		a.Project, a.Agent, a.Machine, a.State, nullString(a.Session), a.Launcher,
		a.Since.UTC(), a.Seen.UTC(), nullTime(a.Wake))
	if err != nil {
		return fmt.Errorf("put the state of %s: %w", a.Agent, err)
	}
	mark(ctx, spec.Moved{Table: spec.MovedAgentStates})
	return nil
}

// SeeAgent is a sign of life: agent of project, hosted on machine, was seen
// alive at at. Its seen_at moves forward to at and never back, and nothing
// else of its row changes. An agent with no row on machine is
// spec.ErrNoAgentState.
func (w *Writer) SeeAgent(ctx context.Context, project, machine, agent string, at time.Time) error {
	if at.IsZero() {
		return fmt.Errorf("a sign of life of %s has no time", agent)
	}
	h := w.moves.of(project, agent)
	if err := h.take(ctx); err != nil {
		return err
	}
	told := func(err error) {
		if err == nil {
			h.seen(at)
		}
		h.give()
	}
	return w.queueTold(ctx, agentStateTable, func(ctx context.Context, tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `UPDATE agent_state SET seen_at = greatest(seen_at, ?)
			WHERE project = ? AND agent = ? AND machine = ?`, at.UTC(), project, agent, machine)
		if err != nil {
			return fmt.Errorf("see %s: %w", agent, err)
		}
		n, err := r.RowsAffected()
		switch {
		case err != nil:
			return fmt.Errorf("see %s: %w", agent, err)
		case n == 0:
			return fmt.Errorf("see %s on %s: %w", agent, machine, spec.ErrNoAgentState)
		}
		return nil
	}, told)
}

// EndSession is the end of the process that session of agent of project ran
// in, seen at at: a crash, a kill or a clean end. It is a mark as a hook's
// session end is (kernel/agentmarks): an agent that ran in session stopped, a
// parked one stays parked, and one in another session is as it was. One that
// names no fleet, agent, session or time is refused before the transaction.
func (w *Writer) EndSession(ctx context.Context, project, agent, session string, at time.Time) error {
	if project == "" || agent == "" || session == "" || at.IsZero() {
		return fmt.Errorf("%w: a session's end names its fleet, agent, session and when it was seen: %q %q %q %s", spec.ErrRefusedRow, project, agent, session, at)
	}
	return w.changeState(ctx, project, agent, agentmarks.Exit(session, at))
}

// AgentStates are project's agent_state rows, by agent, read from the
// database directly: what has committed.
func (w *Writer) AgentStates(ctx context.Context, project string) (out []spec.AgentState, err error) {
	rows, err := w.s.db.QueryContext(ctx, `SELECT project, agent, machine, state, session_id, launcher,
		since, seen_at, wake_at FROM agent_state WHERE project = ? ORDER BY agent`, project)
	if err != nil {
		return nil, fmt.Errorf("read %s's agent states: %w", project, err)
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var a spec.AgentState
		var session sql.NullString
		var wake sql.NullTime
		if err := rows.Scan(&a.Project, &a.Agent, &a.Machine, &a.State, &session, &a.Launcher,
			&a.Since, &a.Seen, &wake); err != nil {
			return nil, fmt.Errorf("read %s's agent states: %w", project, err)
		}
		a.Session = session.String
		if wake.Valid {
			a.Wake = wake.Time
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// checkAgentState is what a lacks to be an agent_state row, nil when
// nothing.
func checkAgentState(a spec.AgentState) error {
	switch {
	case a.Project == "" || a.Agent == "" || a.Machine == "" || a.Launcher == "":
		return fmt.Errorf("an agent state names a project, an agent, a machine and a launcher: %+v", a)
	case !slices.Contains([]string{spec.AgentRunning, spec.AgentParked, spec.AgentStopped}, a.State):
		return fmt.Errorf("%s's state %q is not running, parked or stopped", a.Agent, a.State)
	case a.Since.IsZero() || a.Seen.IsZero():
		return fmt.Errorf("%s's state has no since or no seen time", a.Agent)
	}
	return nil
}

// nullString is s, NULL when it is "".
func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// nullTime is t in UTC, NULL when it is zero.
func nullTime(t time.Time) sql.NullTime { return sql.NullTime{Time: t.UTC(), Valid: !t.IsZero()} }
