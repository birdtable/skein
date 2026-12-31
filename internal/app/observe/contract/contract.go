// Package contract holds the values other packages take from internal/app/observe:
// what a caller gathered of an agent, what a state was derived from, and the answer,
// so a reader that asks observe through a port of its own (view/read's Observer,
// which the wiring fills with observe.Port) names them without importing the Host's
// observe. It imports only the kernel and the state's contract.
package contract

import (
	"context"
	"time"

	statecontract "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Agent is what was gathered of one roster agent before its state is
// derived. A surface fills what it reads; a field it leaves is unread.
type Agent struct {
	// Binding is its binding, nil for none, and BindingErr why it could
	// not be read.
	Binding    *spec.Binding
	BindingErr error
	// Records are the session readings matched to it, and Alive the
	// liveness of the one when there is one.
	Records []spec.SessionRead
	Alive   spec.Tri
	// Ran and Clean are the run ledger's word on its last session
	// (ledger.Ended), when LedgerRead.
	LedgerRead bool
	Ran, Clean spec.Tri
	// Held is a person's stop holding it down; Queued is the plan's hold.
	Held, Queued bool
	// HasTurn is whether its session's transcript holds a turn yet.
	HasTurn spec.Tri
	// Hook is its session's last hook event (Hooks, HookOf), nil where
	// none was read.
	Hook *statecontract.HookReading
	// Transcripts is whether its transcripts say it ran: Yes for one
	// listed, No for none where they were read.
	Transcripts spec.Tri
	// Untrusted is the repository root no config home trusts of its
	// folder, asked only of an agent that ran and did not end cleanly;
	// nil asks nothing.
	Untrusted func() string
}

// Drift is where status and the view decide apart on the same facts today.
// Each surface sets its own branch, so neither answer moved
// with the gathering, and the same-answer test pins each. Each field goes
// once its question is decided, and both surfaces answer alike.
type Drift struct {
	// BoundRuns (status): with no record read, a binding whose
	// session may still run is unknown, never not running. The
	// view reads on to the ledger.
	BoundRuns bool
	// Count (status) words how many records could not be read; nil
	// is the view's "%d session records".
	Count func(n int) string
	// DeadUnlogged (status): a record its process outlived, of an
	// agent the ledger never started, reads not started. Both surfaces take
	// the ledger's word on how a logged run ended; the view leaves
	// an unlogged one unknown.
	DeadUnlogged bool
	// BindingRan (the view): with no record, a binding says the
	// agent ran. Status takes the ledger's word alone.
	BindingRan bool
	// AdoptedDown (status): an adopted agent stopped unexpectedly
	// is its person's, exited. The view does not say so.
	AdoptedDown bool
}

// An Answer is an agent's state, and which of Derive's branches gave it.
type Answer struct {
	statecontract.Derived
	// BoundRuns and AdoptedDown are the branches of Drift's fields of those
	// names, and Several more than one record matching.
	BoundRuns, Several, AdoptedDown bool
	// Unended is an agent with no live record whose ledger holds a start
	// and no clean end.
	Unended bool
}

// An Other is a session no agent claims, by its record alone.
type Other struct {
	PID       int
	Cwd, Name string
	State     statecontract.State
	// Why says what an unknown one's state could not be read from.
	Why string
	// Runs is Yes, or Unread for one whose process could not be told.
	Runs spec.Tri
	// Err is why its record could not be read, nil for one that was.
	Err error
}

// A Project is a roster's sessions as matched: each agent's records, the
// readings no agent matched, and how many of those could not be read,
// any of which could be an agent's.
type Project struct {
	Found      map[string][]spec.SessionRead
	Unmatched  []spec.SessionRead
	Unreadable int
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

// A Member is a roster agent as Candidates takes it: its name, and its
// folder, "" for one that could not be found.
type Member struct{ Name, Dir string }

// A BindingReader reads an agent's session binding: spec.ErrNoBinding where it
// has none, and any other error where it is unread.
type BindingReader func(ctx context.Context, d paths.Dirs, project, agent string) (spec.Binding, error)

// An AtQuery asks for a project's Agents as they were At, reading the
// hook events from From on.
type AtQuery struct {
	Project  string
	Agents   []string
	From, At time.Time
}

// HookRows reads one project's last hook events from skein-engine's rows,
// from from to to, of sessions, every session when none are given, with why
// none could be read.
type HookRows func(ctx context.Context, sessions []string, from, to time.Time) ([]spec.LastHook, error)
