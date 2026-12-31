// Package observe is the one gathering of what runs:
// the sessions the runtime reports, matched to a roster's agents, and each
// agent's state derived from them by one Derive. status, the plan's world
// and the view each read the machine through it, so they cannot drift
// apart without a test saying so.
//
// It reaches no adapter by its package: what it reads is handed in as
// Sources, which the wiring fills, and Gather is the one call that joins
// them into each agent's inputs.
// Every command and the view take an agent's state from Derive.
package observe

import (
	"context"
	"errors"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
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
	// Binding reads one agent's binding.
	Binding observed.BindingReader
	// Ledger is how each agent's last run ended (ledger.Ended).
	Ledger func(ctx context.Context) (ended func(agent string) (ran, clean spec.Tri), err error)
	// Stopped are the agents a person's stop holds down.
	Stopped func(ctx context.Context) (map[string]bool, error)
	// Hooks is the last hook event of each session in found, by session.
	Hooks func(ctx context.Context, found map[string][]spec.SessionRead) (map[string]*contract.HookReading, error)
	// Transcripts are the sessions the runtime wrote a transcript of from
	// dir, by id, under any config home, with why a part of them could not
	// be read. Asked only of an agent no record, no binding and no ledger
	// start speaks for, the one agent they decide.
	Transcripts func(ctx context.Context, dir string) (sessions []string, err error)
	// Untrusted is the root of dir's repository where the runtime does not
	// trust it, "" otherwise; asked only as observed.Agent.Untrusted is.
	Untrusted func(dir string) string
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

// Candidates are project's members as state.Assign matches records to
// them: each one's folder and binding, and the binding of each that could
// not be read, by agent.
func Candidates(ctx context.Context, read observed.BindingReader, d paths.Dirs, project string, members []observed.Member) ([]contract.Candidate, map[string]error) {
	cands := make([]contract.Candidate, 0, len(members))
	unbound := map[string]error{}
	for _, m := range members {
		c := contract.Candidate{Agent: m.Name, Dir: m.Dir}
		switch b, err := read(ctx, d, project, m.Name); {
		case err == nil:
			c.Binding = &b
		case !errors.Is(err, spec.ErrNoBinding):
			unbound[m.Name] = err
		}
		cands = append(cands, c)
	}
	return cands, unbound
}

// Match is reads assigned to cands (state.Assign, in its order), a folder in
// another spelling by the file system's word (spec.WiredSameFolder).
func Match(reads []spec.SessionRead, cands []contract.Candidate) observed.Project {
	found, none := state.Assign(reads, nil, cands, spec.WiredSameFolder())
	p := observed.Project{Found: found, Unmatched: none}
	for _, rd := range none {
		if rd.Err != nil {
			p.Unreadable++
		}
	}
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
