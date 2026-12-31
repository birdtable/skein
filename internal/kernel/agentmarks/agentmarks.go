// Package agentmarks is each agent's agent_state row as the fold of what the
// Engine is told: the round's sight of it, a ledger line of its start, park
// or close, its session's start and end, and its session's process ending.
// Each is a mark at its time, found by its id; the row is what an agent's
// marks say in their order, so the same marks, come in any order and any
// number of times, make the same row. It reads and writes nothing: who keeps
// the marks sends the row to the database (spec.AgentStateChange).
package agentmarks

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"slices"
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

// A Mark is one thing the Engine was told of an agent, at its time and found
// by its id. seen is the sign of life it gives, zero for none.
type Mark struct {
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
func (m Mark) before(o Mark) bool {
	return m.at.Before(o.at) || (m.at.Equal(o.at) && m.id < o.id)
}

// Marks are one agent's marks, in their order, each id once. The zero Marks
// are none.
type Marks struct {
	marks []Mark
	// seen is the latest sign of life given apart from a mark.
	seen time.Time
}

// From are the marks of an agent whose row the database holds as row, nil
// for none: the row as the one mark it is.
func From(row *spec.AgentState) Marks {
	if row == nil {
		return Marks{}
	}
	return Marks{marks: []Mark{sightOf(*row, "\x00held")}}
}

// Clone is a copy of a that shares nothing with it.
func (a Marks) Clone() Marks { return Marks{marks: slices.Clone(a.marks), seen: a.seen} }

// Add puts m among the marks in its order, and is false when its id is held:
// a mark given again changes nothing.
func (a *Marks) Add(m Mark) bool {
	if slices.ContainsFunc(a.marks, func(h Mark) bool { return h.id == m.id }) {
		return false
	}
	i, _ := slices.BinarySearchFunc(a.marks, m, func(h, m Mark) int {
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
		a.marks = append([]Mark{base}, a.marks[maxMarks/2:]...)
	}
	return true
}

// Saw moves the sign of life held apart from any mark forward to at, and
// never back.
func (a *Marks) Saw(at time.Time) {
	if at.After(a.seen) {
		a.seen = rowTime(at)
	}
}

// Row is the row the marks say, with no project and no agent, and whether
// it is one.
func (a Marks) Row() (spec.AgentState, bool) { return foldMarks(a.marks, a.seen) }

// foldMarks is the row marks say, in their order, with seen the latest sign
// of life given apart from them, and whether it is a row: one with no state,
// machine or launcher yet is none.
func foldMarks(marks []Mark, seen time.Time) (spec.AgentState, bool) {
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
func sightOf(row spec.AgentState, id string) Mark {
	at := row.Since
	if row.Seen.After(at) {
		at = row.Seen
	}
	return Mark{at: rowTime(at), id: id, kind: markSight, state: row.State, since: rowTime(row.Since),
		seen: rowTime(row.Seen), wake: row.Wake, machine: row.Machine, session: row.Session, launcher: row.Launcher}
}

// Sight is the round's sight of an agent, a: its row whole, as of the later
// of its Since and Seen.
func Sight(a spec.AgentState) Mark {
	return sightOf(a, fmt.Sprintf("sight:%s/%s/%s/%s/%s", a.State, a.Session, a.Launcher, a.Machine,
		a.Since.UTC().Format(time.RFC3339Nano)+"/"+a.Seen.UTC().Format(time.RFC3339Nano)+"/"+a.Wake.UTC().Format(time.RFC3339Nano)))
}

// Exit is the end, seen at at, of the process session ran in.
func Exit(session string, at time.Time) Mark {
	m := Mark{at: rowTime(at), kind: markEnded, session: session}
	m.id = "exit:" + session + "/" + m.at.Format(time.RFC3339Nano)
	return m
}

// OfEvent is the mark a hook's event e gives its agent, and whether it gives
// one: a session's start or end.
func OfEvent(e spec.SpoolEvent) (Mark, bool) {
	m := Mark{at: rowTime(e.TS), id: "event:" + e.ID, machine: e.Machine, session: e.Session}
	switch e.Kind {
	case spec.SpoolSessionStart:
		m.kind, m.seen = markRunning, m.at
	case spec.SpoolSessionEnd:
		m.kind = markEnded
	default:
		return m, false
	}
	return m, e.OfAgent()
}

// OfLine is the mark a ledger line's members give its agent, and whether
// they give one: a start, a resume, an adoption, a park or a close. The
// line is found by the sha256 of its members as given.
func OfLine(members map[string]jsontext.Value) (Mark, string, bool) {
	var line struct {
		At      time.Time `json:"at"`
		Agent   string    `json:"agent"`
		Action  string    `json:"action"`
		Machine string    `json:"machine"`
		Session string    `json:"session"`
	}
	b, err := json.Marshal(members)
	if err != nil || json.Unmarshal(b, &line) != nil || line.Agent == "" || line.At.IsZero() {
		return Mark{}, "", false
	}
	v := jsontext.Value(b)
	if v.Canonicalize() != nil {
		return Mark{}, "", false
	}
	sum := sha256.Sum256(v)
	m := Mark{at: rowTime(line.At), id: "line:" + hex.EncodeToString(sum[:]), machine: line.Machine, session: line.Session}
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

// rowTime is t as a row holds it: in UTC, to the microsecond.
func rowTime(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }
