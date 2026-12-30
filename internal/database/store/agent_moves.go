//go:build cgo

package store

// Each agent's agent_state row as the fold of what the Engine is told: the
// round's sight of it, a ledger line of its start, park or close, its
// session's start and end, and its session's process ending. Each is a mark at its time, found by its id; the
// row is what an agent's marks say in their order, so the same marks, come
// in any order and any number of times, write the same row.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// What a mark says of its agent.
const (
	// markSight is the round's sight, or the row held when the writer
	// opened: the state, session, launcher, machine and wake as read.
	markSight = iota
	// markRunning is a start, a resume or an adoption, or a session's
	// start: the agent runs, in the mark's session where it names one.
	markRunning
	// markParked is a park: the agent's session is kept for its next start.
	markParked
	// markClosed is a close: the agent stopped, with no session.
	markClosed
	// markEnded is a session's end, or its process's: an agent that ran stopped; a parked one
	// stays parked, its end the park's.
	markEnded
)

// maxMarks is the most marks one agent keeps: past it, the older half are
// folded into one mark, and a mark from before them comes too late to move
// the row.
const maxMarks = 128

// An agentMark is one thing the Engine was told of an agent, at its time and
// found by its id. seen is the sign of life it gives, zero for none.
type agentMark struct {
	at                         time.Time
	id                         string
	kind                       int
	state                      string // a sight's
	since                      time.Time
	seen                       time.Time
	wake                       time.Time
	machine, session, launcher string
}

// before is whether m comes before o: by time, then by id.
func (m agentMark) before(o agentMark) bool {
	return m.at.Before(o.at) || (m.at.Equal(o.at) && m.id < o.id)
}

// agentMarks are one agent's marks, in their order, each id once.
type agentMarks struct {
	marks []agentMark
	// seen is the latest sign of life given apart from a mark.
	seen time.Time
	// based is whether the row held when the writer opened was read in.
	based bool
}

// holds is whether a mark of id is among the marks.
func (a *agentMarks) holds(id string) bool {
	return slices.ContainsFunc(a.marks, func(h agentMark) bool { return h.id == id })
}

// add puts m among the marks in its order, and is false when its id is held:
// a mark given again changes nothing.
func (a *agentMarks) add(m agentMark) bool {
	if a.holds(m.id) {
		return false
	}
	i, _ := slices.BinarySearchFunc(a.marks, m, func(h, m agentMark) int {
		if h.before(m) {
			return -1
		}
		return 1
	})
	a.marks = slices.Insert(a.marks, i, m)
	if len(a.marks) > maxMarks {
		half := a.marks[:maxMarks/2]
		row, _ := foldMarks(half, time.Time{})
		last := half[len(half)-1]
		base := sightOf(row, "\x00folded:"+last.id)
		base.at = last.at
		a.marks = append([]agentMark{base}, a.marks[maxMarks/2:]...)
	}
	return true
}

// foldMarks is the row marks say, in their order, with seen the latest sign
// of life given apart from them, and whether it is a row: one with no state,
// machine or launcher yet is none.
func foldMarks(marks []agentMark, seen time.Time) (spec.AgentState, bool) {
	var a spec.AgentState
	for _, m := range marks {
		was := a.State
		switch m.kind {
		case markSight:
			a.State, a.Session, a.Wake = m.state, m.session, m.wake
			a.Launcher, a.Machine = cmp.Or(m.launcher, a.Launcher), cmp.Or(m.machine, a.Machine)
		case markRunning:
			a.State, a.Session, a.Wake = spec.AgentRunning, cmp.Or(m.session, a.Session), time.Time{}
			a.Machine = cmp.Or(m.machine, a.Machine)
		case markParked:
			a.State = spec.AgentParked
		case markClosed:
			a.State, a.Session, a.Wake = spec.AgentStopped, "", time.Time{}
		case markEnded:
			if a.State == spec.AgentRunning && (m.session == "" || m.session == a.Session) {
				a.State, a.Session = spec.AgentStopped, ""
			}
		}
		switch {
		case a.State != was && m.kind == markSight:
			a.Since = m.since
		case a.State != was:
			a.Since = m.at
		}
		if m.seen.After(seen) {
			seen = m.seen
		}
	}
	a.Seen = seen
	return a, a.State != "" && a.Machine != "" && a.Launcher != "" && !a.Since.IsZero() && !a.Seen.IsZero()
}

// sightOf is the mark row is, as a sight found by id at the later of its
// since and seen.
func sightOf(row spec.AgentState, id string) agentMark {
	at := row.Since
	if row.Seen.After(at) {
		at = row.Seen
	}
	return agentMark{at: rowTime(at), id: id, kind: markSight, state: row.State, since: rowTime(row.Since),
		seen: rowTime(row.Seen), wake: row.Wake, machine: row.Machine, session: row.Session, launcher: row.Launcher}
}

// agentMoves are the marks of each agent of each fleet the writer has been
// told of since it opened.
type agentMoves struct {
	mu     sync.Mutex
	fleets map[string]map[string]*agentMarks
}

// of is agent of project's marks, made empty when there are none. a.mu is
// held.
func (a *agentMoves) of(project, agent string) *agentMarks {
	if a.fleets == nil {
		a.fleets = map[string]map[string]*agentMarks{}
	}
	f := a.fleets[project]
	if f == nil {
		f = map[string]*agentMarks{}
		a.fleets[project] = f
	}
	m := f[agent]
	if m == nil {
		m = &agentMarks{}
		f[agent] = m
	}
	return m
}

// move takes m in for agent of project and writes the row its marks then
// say in tx, which a mark already held, or marks that make no row yet, leave
// as it is. An agent's first mark since the writer opened reads its row in
// first, as the mark it was then. A mark is held only while its row is: one
// whose transaction does not commit is let go with it.
func (w *Writer) move(ctx context.Context, tx *sql.Tx, project, agent string, m agentMark) error {
	w.moves.mu.Lock()
	defer w.moves.mu.Unlock()
	marks := w.moves.of(project, agent)
	if marks.based && marks.holds(m.id) {
		return nil
	}
	was := agentMarks{marks: slices.Clone(marks.marks), seen: marks.seen, based: marks.based}
	onRollback(ctx, func() {
		w.moves.mu.Lock()
		defer w.moves.mu.Unlock()
		*marks = was
	})
	if !marks.based {
		row, ok, err := heldRow(ctx, tx, project, agent)
		if err != nil {
			return err
		}
		if ok {
			marks.add(sightOf(row, "\x00held"))
		}
		marks.based = true
	}
	if !marks.add(m) {
		return nil
	}
	row, ok := foldMarks(marks.marks, marks.seen)
	if !ok {
		return nil
	}
	row.Project, row.Agent = project, agent
	return putStateRow(ctx, tx, row)
}

// saw moves the sign of life the marks of agent of project hold apart from
// any mark forward to at, where it holds them.
func (w *Writer) saw(project, agent string, at time.Time) {
	w.moves.mu.Lock()
	defer w.moves.mu.Unlock()
	if f := w.moves.fleets[project]; f != nil && f[agent] != nil && at.After(f[agent].seen) {
		f[agent].seen = rowTime(at)
	}
}

// heldRow is agent of project's agent_state row as tx reads it, and whether
// it has one.
func heldRow(ctx context.Context, tx *sql.Tx, project, agent string) (spec.AgentState, bool, error) {
	a := spec.AgentState{Project: project, Agent: agent}
	var session sql.NullString
	var wake sql.NullTime
	err := tx.QueryRowContext(ctx, `SELECT machine, state, session_id, launcher, since, seen_at, wake_at
		FROM agent_state WHERE project = ? AND agent = ?`, project, agent).
		Scan(&a.Machine, &a.State, &session, &a.Launcher, &a.Since, &a.Seen, &wake)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return a, false, nil
	case err != nil:
		return a, false, fmt.Errorf("read the state of %s: %w", agent, err)
	}
	a.Session, a.Wake = session.String, wake.Time
	return a, true, nil
}

// sessionMark is the mark a hook's event e gives its agent, and whether it gives
// one: a session's start or end.
func sessionMark(e spec.SpoolEvent) (agentMark, bool) {
	m := agentMark{at: rowTime(e.TS), id: "event:" + e.ID, machine: e.Machine, session: e.Session}
	switch e.Kind {
	case spec.SpoolSessionStart:
		m.kind, m.seen = markRunning, m.at
	case spec.SpoolSessionEnd:
		m.kind = markEnded
	default:
		return m, false
	}
	return m, e.Src == sourceHook && e.Project != "" && e.Agent != "" && e.Session != "" && e.InstanceOf == ""
}

// lineMark is the mark a ledger line's members give its agent, and whether
// they give one: a start, a resume, an adoption, a park or a close. The
// line is found by the sha256 of its members as given.
func lineMark(members map[string]jsontext.Value) (agentMark, string, bool) {
	var line struct {
		At      time.Time `json:"at"`
		Agent   string    `json:"agent"`
		Action  string    `json:"action"`
		Machine string    `json:"machine"`
		Session string    `json:"session"`
	}
	b, err := json.Marshal(members)
	if err != nil || json.Unmarshal(b, &line) != nil || line.Agent == "" || line.At.IsZero() {
		return agentMark{}, "", false
	}
	v := jsontext.Value(b)
	if v.Canonicalize() != nil {
		return agentMark{}, "", false
	}
	sum := sha256.Sum256(v)
	m := agentMark{at: rowTime(line.At), id: "line:" + hex.EncodeToString(sum[:]), machine: line.Machine, session: line.Session}
	switch line.Action {
	case spec.LedgerStarted, spec.LedgerResumed, spec.LedgerAdopted:
		m.kind, m.seen = markRunning, m.at
	case spec.LedgerParked:
		m.kind = markParked
	case spec.LedgerClosed:
		m.kind = markClosed
	default:
		return m, "", false
	}
	return m, line.Agent, true
}
