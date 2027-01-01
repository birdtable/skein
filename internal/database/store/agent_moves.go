//go:build cgo

package store

// An agent's agent_state row moved by what the Engine is told of it. The row
// is worked out before the write is queued, from the marks the Engine holds
// (kernel/agentmarks), and goes in with the row it was worked out over
// (spec.AgentStateChange), so no rule of the Engine's runs in the
// transaction.

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/agentmarks"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// agentMoves are the agents of each fleet the writer has been told of since
// it opened, by project and agent.
type agentMoves struct {
	mu     sync.Mutex
	agents map[[2]string]*agentHeld
}

// An agentHeld is what the Engine holds of one agent: its marks, and its row
// as the database last took it. turn holds one while a write of the agent's
// row is worked out and until it has ended, so each is worked out over the
// one before it; the rest is its holder's.
type agentHeld struct {
	turn  chan struct{}
	based bool // whether the database's row was read in
	marks agentmarks.Marks
	row   *spec.AgentState // nil for none
}

// base takes row, the one the database holds, as all that is known.
func (h *agentHeld) base(row *spec.AgentState) {
	h.marks, h.row, h.based = agentmarks.From(row), row, true
}

// of is what is held of agent of project, made empty when there is none.
func (a *agentMoves) of(project, agent string) *agentHeld {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.agents == nil {
		a.agents = map[[2]string]*agentHeld{}
	}
	h := a.agents[[2]string{project, agent}]
	if h == nil {
		h = &agentHeld{turn: make(chan struct{}, 1)}
		a.agents[[2]string{project, agent}] = h
	}
	return h
}

// take waits for the agent's turn, or for ctx to end; give hands it on.
func (h *agentHeld) take(ctx context.Context) error {
	select {
	case h.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *agentHeld) give() { <-h.turn }

// An agentMove is a mark given to an agent of a fleet.
type agentMove struct {
	project, agent string
	mark           agentmarks.Mark
	// sign is set for a sign of life: where the agent's row is on sign's
	// machine only its Seen moves, and elsewhere mark is added.
	sign *spec.AgentState
}

// An agentTurn is one write's hold on the agents it moves, from before their
// rows are worked out until the write has ended.
type agentTurn struct {
	changes []spec.AgentStateChange
	agents  []agentDraft
}

// An agentDraft is an agent as it is once the write commits: its marks, and
// its row where they make one.
type agentDraft struct {
	project, agent string
	held           *agentHeld
	marks          agentmarks.Marks
	row            *spec.AgentState
}

// changing has send queue the write that moves makes, given the agents' rows
// as they then are and the func to call once as the write ends: a mark is
// held only once its row is. A mark held already, or marks that make no row
// yet, change no row. Where another row came in between, they are worked out
// again over that one, until they are kept or ctx ends.
func (w *Writer) changing(ctx context.Context, moves []agentMove, send func(changes []spec.AgentStateChange, told func(error)) error) error {
	for {
		t, err := w.workOut(ctx, moves)
		if err != nil {
			return err
		}
		err = send(t.changes, t.end)
		if way, _ := errors.AsType[*spec.AgentStateInTheWay](err); way == nil {
			return err
		}
	}
}

// given takes m into d: its mark, or for a sign of life of an agent whose row
// is on the sign's machine its seen time alone. It is whether a mark was added.
func (d *agentDraft) given(m agentMove) bool {
	if m.sign == nil || d.row == nil || d.row.Machine != m.sign.Machine {
		return d.marks.Add(m.mark)
	}
	d.marks.Saw(m.sign.Seen)
	if m.sign.Seen.After(d.row.Seen) {
		row := *d.row
		row.Seen = rowTime(m.sign.Seen)
		d.row = &row
	}
	return false
}

// workOut takes the turns of the agents of moves, in one order for every
// write, and works out the row each then has.
func (w *Writer) workOut(ctx context.Context, moves []agentMove) (t *agentTurn, err error) {
	moves = slices.Clone(moves)
	slices.SortStableFunc(moves, func(a, b agentMove) int {
		return cmp.Or(cmp.Compare(a.project, b.project), cmp.Compare(a.agent, b.agent))
	})
	t = &agentTurn{}
	defer func() {
		if err != nil {
			t.end(err)
		}
	}()
	for len(moves) > 0 {
		m, n := moves[0], 1
		for n < len(moves) && moves[n].project == m.project && moves[n].agent == m.agent {
			n++
		}
		h := w.moves.of(m.project, m.agent)
		if err := h.take(ctx); err != nil {
			return t, err
		}
		t.agents = append(t.agents, agentDraft{project: m.project, agent: m.agent, held: h})
		if !h.based {
			row, err := heldRow(ctx, w.s.db, m.project, m.agent)
			if err != nil {
				return t, err
			}
			h.base(row)
		}
		d := &t.agents[len(t.agents)-1]
		d.marks, d.row = h.marks.Clone(), h.row
		d.apply(moves[:n])
		if d.row != h.row {
			t.changes = append(t.changes, spec.AgentStateChange{To: *d.row, Over: h.row})
		}
		moves = moves[n:]
	}
	return t, nil
}

// apply takes moves, all of d's agent, into d, its row made again where a
// mark was added.
func (d *agentDraft) apply(moves []agentMove) {
	added := false
	for _, m := range moves {
		added = d.given(m) || added
	}
	if row, ok := d.marks.Row(); ok && added {
		row.Project, row.Agent = d.project, d.agent
		d.row = &row
	}
}

// end is the write's end, err where it did not commit: the agents' marks are
// held with their rows, or are as they were. The row in the way of one is
// taken as all that is known of it.
func (t *agentTurn) end(err error) {
	way, _ := errors.AsType[*spec.AgentStateInTheWay](err)
	for _, d := range t.agents {
		switch {
		case err == nil:
			d.held.marks, d.held.row = d.marks, d.row
		case way != nil && way.Project == d.project && way.Agent == d.agent:
			d.held.base(way.Held)
		}
		d.held.give()
	}
}

// ChangeAgent writes c's row, and the event or the line that made it, in one
// transaction, if the agent's row is still the one c was worked out over:
// else it is a *spec.AgentStateInTheWay with the row there, and nothing is
// written. An event or a line PutEvent or RecordLine would refuse, or both
// at once, is spec.ErrRefusedRow.
func (w *Writer) ChangeAgent(ctx context.Context, c spec.AgentChange) error {
	wr, table, err := w.changeWrite(c)
	if err != nil {
		return err
	}
	return w.queueTo(ctx, table, wr)
}

// changeWrite is ChangeAgent's write and the table it moves, or why it is
// refused before the transaction.
func (w *Writer) changeWrite(c spec.AgentChange) (write, string, error) {
	if err := checkAgentState(c.State.To); err != nil {
		return nil, "", err
	}
	states := []spec.AgentStateChange{c.State}
	switch {
	case c.Event != nil && c.Line != nil:
		return nil, "", fmt.Errorf("%w: a change of %s's state brings an event and a ledger line", spec.ErrRefusedRow, c.State.To.Agent)
	case c.Event != nil:
		wr, err := eventWrite(*c.Event, c.Payload)
		if err != nil {
			return nil, "", err
		}
		return w.keepingHooks(changingStates(states, wr), *c.Event), eventsTable, nil
	case c.Line != nil:
		return changingStates(states, recordWrite(c.State.To.Project, c.Line, nil)), "", nil
	}
	return changingStates(states, nil), agentStateTable, nil
}

// changingStates is wr, nil for none, with the rows of states, each on its
// condition: all of it is written, or none.
func changingStates(states []spec.AgentStateChange, wr write) write {
	return func(ctx context.Context, tx *sql.Tx) error {
		for _, s := range states {
			held, err := heldRow(ctx, tx, s.To.Project, s.To.Agent)
			if err != nil {
				return err
			}
			if !spec.SameAgentState(held, s.Over) {
				return &spec.AgentStateInTheWay{Project: s.To.Project, Agent: s.To.Agent, Held: held}
			}
			if err := putStateRow(ctx, tx, s.To); err != nil {
				return err
			}
		}
		if wr == nil {
			return nil
		}
		return wr(ctx, tx)
	}
}

// changeState gives agent of project the mark m, which nothing kept brings.
func (w *Writer) changeState(ctx context.Context, project, agent string, m agentmarks.Mark) error {
	return w.changing(ctx, []agentMove{{project: project, agent: agent, mark: m}}, func(states []spec.AgentStateChange, told func(error)) error {
		if len(states) == 0 {
			told(nil)
			return nil
		}
		return w.queueTold(ctx, agentStateTable, changingStates(states, nil), told)
	})
}

// stateColumns are an agent_state row's but its key, in the order
// putStateRow writes them and heldRow reads them.
const stateColumns = `machine, state, session_id, launcher, since, seen_at, wake_at`

// The state of one agent, put and read at each of its moves.
var (
	statePut  = newUpsert(agentStateTable, `project, agent`, stateColumns)                          //nolint:gochecknoglobals // a statement's text, hot (hot.go)
	stateRead = hot(`SELECT ` + stateColumns + ` FROM agent_state WHERE project = ? AND agent = ?`) //nolint:gochecknoglobals // a statement's text, hot (hot.go)
)

// heldRow is agent of project's agent_state row as q reads it, nil when it
// has none.
func heldRow(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, project, agent string,
) (*spec.AgentState, error) {
	a := spec.AgentState{Project: project, Agent: agent}
	var session sql.NullString
	var wake sql.NullTime
	err := q.QueryRowContext(ctx, stateRead, project, agent).
		Scan(&a.Machine, &a.State, &session, &a.Launcher, &a.Since, &a.Seen, &wake)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil //nolint:nilnil // no row is an answer, as a condition's Over is
	case err != nil:
		return nil, fmt.Errorf("read the state of %s: %w", agent, err)
	}
	a.Session, a.Wake = session.String, wake.Time
	return &a, nil
}

// seen takes at as the agent's sign of life, once its row holds it.
func (h *agentHeld) seen(at time.Time) {
	if !h.based || h.row == nil {
		h.based = false // its row is read as it is next moved
		return
	}
	h.marks.Saw(at)
	if at.After(h.row.Seen) {
		row := *h.row
		row.Seen = rowTime(at)
		h.row = &row
	}
}
