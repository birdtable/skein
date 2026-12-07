// Package observe is the one gathering of what runs:
// the sessions the runtime reports, matched to a roster's agents, and each
// agent's state derived from them by one Derive. status, the plan's world
// and the view each read the machine through it, so they cannot drift
// apart without a test saying so.
//
// It reaches no adapter by its package: the runtime's session list and
// the process table's liveness are handed in as Sources, which the wiring
// fills, and the hook events are read through the index (Hooks).
// Every command and the view take an agent's state from Derive.
package observe

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Sources are what an observation reads, in order: the hook events, the
// runtime's list, then its records. A nil source is
// one not read, never one that read nothing.
type Sources struct {
	// Sessions is the runtime's word on every session it runs, across the
	// config homes: its own list first, then its records. unread is each
	// home or source that could not be read, and noList each home whose own
	// list could not be (also in unread).
	Sessions func(ctx context.Context) (reads []spec.SessionRead, unread, noList []string)
	// Alive is the process table's word on a record's pid.
	Alive spec.Liveness
}

// An Observation is the machine's sessions as read.
type Observation struct {
	Reads []spec.SessionRead
	// NoList is each home whose own list could not be read: its records
	// stand in for state, but a session missing from them may still run.
	NoList []string
}

// Machine reads the sessions s names, and says what it could not read.
func Machine(ctx context.Context, s Sources) (Observation, []string) {
	if s.Sessions == nil {
		return Observation{}, []string{"the runtime's sessions: no reader"}
	}
	reads, unread, noList := s.Sessions(ctx)
	return Observation{Reads: reads, NoList: noList}, unread
}

// A BindingReader reads an agent's session binding: spec.ErrNoBinding where it
// has none, and any other error where it is unread.
type BindingReader func(d paths.Dirs, project, agent string) (spec.Binding, error)

// A Member is a roster agent as Candidates takes it: its name, and its
// folder, "" for one that could not be found.
type Member struct{ Name, Dir string }

// Candidates are project's members as state.Assign matches records to
// them: each one's folder and binding, and the binding of each that could
// not be read, by agent.
func Candidates(read BindingReader, d paths.Dirs, project string, members []Member) ([]state.Candidate, map[string]error) {
	cands := make([]state.Candidate, 0, len(members))
	unbound := map[string]error{}
	for _, m := range members {
		c := state.Candidate{Agent: m.Name, Dir: m.Dir}
		switch b, err := read(d, project, m.Name); {
		case err == nil:
			c.Binding = &b
		case !errors.Is(err, spec.ErrNoBinding):
			unbound[m.Name] = err
		}
		cands = append(cands, c)
	}
	return cands, unbound
}

// A Project is a roster's sessions as matched: each agent's records, the
// readings no agent matched, and how many of those could not be read,
// any of which could be an agent's.
type Project struct {
	Found      map[string][]spec.SessionRead
	Unmatched  []spec.SessionRead
	Unreadable int
}

// Match is reads assigned to cands (state.Assign, in its order).
func Match(reads []spec.SessionRead, cands []state.Candidate) Project {
	found, none := state.Assign(reads, nil, cands)
	p := Project{Found: found, Unmatched: none}
	for _, rd := range none {
		if rd.Err != nil {
			p.Unreadable++
		}
	}
	return p
}

// Living is p with the readings whose process is gone dropped from each
// agent that more than one reading matched, while one that may run is left:
// a session record its process outlived, or a list
// entry for a pid that is gone, is not a second session, and does not make
// the agent "2 sessions match". An agent all of whose readings are gone
// keeps them all: which one it was is not decided here. alive is each
// reading's liveness; an unread one is kept.
func (p Project) Living(alive func(spec.SessionRead) spec.Tri) Project {
	found := make(map[string][]spec.SessionRead, len(p.Found))
	for agent, rds := range p.Found {
		var live []spec.SessionRead
		for _, rd := range rds {
			if len(rds) == 1 || alive(rd) != spec.No {
				live = append(live, rd)
			}
		}
		if len(live) == 0 {
			live = rds
		}
		found[agent] = live
	}
	p.Found = found
	return p
}

// Alive is a reading's liveness by alive: unread for a reading that could
// not be read, or with no liveness to ask.
func Alive(rd spec.SessionRead, alive spec.Liveness) spec.Tri {
	if rd.Err != nil || alive == nil {
		return spec.Unread
	}
	return alive(rd.Record.PID, rd.Record.ProcStart)
}
