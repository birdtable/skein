//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.ShownAgents = (*Writer)(nil)

// agentShownTable is the table of what a screen shows of each agent.
const agentShownTable = spec.MovedAgentShown

const shownColumns = `agent, state, state_why, state_note, state_asks, state_source, state_since, state_at,
	context_used, context_limit, context_why, context_at, dirty, unpushed, work_why, work_at, need, need_why, need_at,
	pane, pane_exit, pane_why, pane_started, pane_at`

// shownRead is a fleet's rows, read at each write of them.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var shownRead = hot(`SELECT ` + shownColumns + ` FROM agent_shown WHERE project = ? ORDER BY agent`)

// shownPut puts one agent's row.
//
//nolint:gochecknoglobals // a statement's text, hot (hot.go)
var shownPut = hot(`INSERT INTO agent_shown (project, ` + shownColumns + `)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (project, agent) DO UPDATE SET state = excluded.state, state_why = excluded.state_why,
	state_note = excluded.state_note, state_asks = excluded.state_asks, state_source = excluded.state_source,
	state_since = excluded.state_since, state_at = excluded.state_at, context_used = excluded.context_used,
	context_limit = excluded.context_limit, context_why = excluded.context_why, context_at = excluded.context_at,
	dirty = excluded.dirty, unpushed = excluded.unpushed, work_why = excluded.work_why, work_at = excluded.work_at,
	need = excluded.need, need_why = excluded.need_why, need_at = excluded.need_at,
	pane = excluded.pane, pane_exit = excluded.pane_exit, pane_why = excluded.pane_why,
	pane_started = excluded.pane_started, pane_at = excluded.pane_at`)

// ShowAgents is spec.ShownAgents's, one transaction for all of shown. Each
// agent whose row it wrote is announced by name, and no other.
func (w *Writer) ShowAgents(ctx context.Context, project string, shown []spec.AgentShown) error {
	if project == "" {
		return fmt.Errorf("%w: what is shown of agents names its fleet", spec.ErrRefusedRow)
	}
	var refused []error
	var sound []spec.AgentShown
	for _, s := range shown {
		if err := s.Check(); err != nil {
			refused = append(refused, err)
			continue
		}
		sound = append(sound, s)
	}
	if len(sound) == 0 {
		return errors.Join(refused...)
	}
	err := w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := agentsShown(ctx, tx, project)
		if err != nil {
			return err
		}
		held := make(map[string]spec.AgentShown, len(rows))
		for _, r := range rows {
			held[r.Agent] = r
		}
		now := time.Now()
		for _, s := range sound {
			next, moved := held[s.Agent].With(s, now)
			if !moved {
				continue
			}
			if _, err := tx.ExecContext(ctx, shownPut, append([]any{project}, shownValues(next)...)...); err != nil {
				return fmt.Errorf("put what is shown of %s: %w", s.Agent, refusedRow(err))
			}
			held[s.Agent] = next
			mark(ctx, spec.Moved{Table: agentShownTable, Agent: s.Agent})
		}
		return nil
	})
	return errors.Join(append(refused, err)...)
}

// DropShown is spec.ShownAgents's, one transaction for all of agents. Each
// whose row it dropped is announced by name, and no other.
func (w *Writer) DropShown(ctx context.Context, project string, agents []string) error {
	if project == "" || slices.Contains(agents, "") {
		return fmt.Errorf("%w: a drop of what is shown names its fleet and each agent", spec.ErrRefusedRow)
	}
	if len(agents) == 0 {
		return nil
	}
	return w.queue(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, a := range agents {
			res, err := tx.ExecContext(ctx, `DELETE FROM agent_shown WHERE project = ? AND agent = ?`, project, a)
			if err != nil {
				return fmt.Errorf("drop what is shown of %s: %w", a, err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("drop what is shown of %s: %w", a, err)
			}
			if n > 0 {
				mark(ctx, spec.Moved{Table: agentShownTable, Agent: a})
			}
		}
		return nil
	})
}

// AgentsShown is spec.ShownAgents's, read from the database directly: what
// has committed.
func (w *Writer) AgentsShown(ctx context.Context, project string) ([]spec.AgentShown, error) {
	return agentsShown(ctx, w.s.db, project)
}

// agentsShown reads project's rows from q, a transaction or the database.
func agentsShown(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, project string) ([]spec.AgentShown, error) {
	rows, err := q.QueryContext(ctx, shownRead, project)
	if err != nil {
		return nil, fmt.Errorf("read what is shown of %s's agents: %w", project, err)
	}
	defer rows.Close() //nolint:errcheck // a read
	var out []spec.AgentShown
	for rows.Next() {
		s, err := scanShown(rows)
		if err != nil {
			return nil, fmt.Errorf("read what is shown of %s's agents: %w", project, err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read what is shown of %s's agents: %w", project, err)
	}
	return out, nil
}

// scanShown is the agent rows stands at. A value whose time is NULL was not
// told yet.
func scanShown(rows *sql.Rows) (spec.AgentShown, error) {
	var agent string
	var state, stateWhy, note, asks, source, contextWhy, workWhy, need, needWhy, pane, paneWhy sql.NullString
	var since, stateAt, contextAt, workAt, needAt, paneStarted, paneAt sql.NullTime
	var used, limit, dirty, unpushed, exit sql.NullInt64
	if err := rows.Scan(&agent, &state, &stateWhy, &note, &asks, &source, &since, &stateAt,
		&used, &limit, &contextWhy, &contextAt, &dirty, &unpushed, &workWhy, &workAt, &need, &needWhy, &needAt,
		&pane, &exit, &paneWhy, &paneStarted, &paneAt); err != nil {
		return spec.AgentShown{}, err
	}
	s := spec.AgentShown{Agent: agent}
	if stateAt.Valid {
		s.State = &spec.ShownState{State: state.String, Why: stateWhy.String, Note: note.String, Asks: asks.String,
			Source: source.String, Since: timeOf(since), At: timeOf(stateAt)}
	}
	if contextAt.Valid {
		s.Context = &spec.ShownContext{Used: countOf(used), Limit: int(limit.Int64), Why: contextWhy.String, At: timeOf(contextAt)}
	}
	if workAt.Valid {
		s.Work = &spec.ShownWork{Dirty: countOf(dirty), Unpushed: countOf(unpushed), Why: workWhy.String, At: timeOf(workAt)}
	}
	if needAt.Valid {
		s.Need = &spec.ShownNeed{Need: need.String, Why: needWhy.String, At: timeOf(needAt)}
	}
	if paneAt.Valid {
		s.Pane = &spec.ShownPane{Pane: pane.String, Exit: countOf(exit), Why: paneWhy.String, Started: timeOf(paneStarted), At: timeOf(paneAt)}
	}
	return s, nil
}

// shownValues is s as shownColumns' values, NULL for each value not told.
func shownValues(s spec.AgentShown) []any {
	var st spec.ShownState
	if s.State != nil {
		st = *s.State
	}
	var c spec.ShownContext
	if s.Context != nil {
		c = *s.Context
	}
	var wk spec.ShownWork
	if s.Work != nil {
		wk = *s.Work
	}
	var n spec.ShownNeed
	if s.Need != nil {
		n = *s.Need
	}
	var p spec.ShownPane
	if s.Pane != nil {
		p = *s.Pane
	}
	return []any{s.Agent, null(st.State), null(st.Why), null(st.Note), null(st.Asks), null(st.Source), nullTime(st.Since), nullTime(st.At),
		nullCount(c.Used), sql.NullInt64{Int64: int64(c.Limit), Valid: c.Limit > 0}, null(c.Why), nullTime(c.At),
		nullCount(wk.Dirty), nullCount(wk.Unpushed), null(wk.Why), nullTime(wk.At), null(n.Need), null(n.Why), nullTime(n.At),
		null(p.Pane), nullCount(p.Exit), null(p.Why), nullTime(p.Started), nullTime(p.At)}
}

// nullCount is n as a column takes it, NULL for unread.
func nullCount(n *int) sql.NullInt64 {
	if n == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*n), Valid: true}
}

// countOf is a column's count, nil for NULL.
func countOf(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}
