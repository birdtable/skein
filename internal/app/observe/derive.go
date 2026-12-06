package observe

import (
	"fmt"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Agent is what was gathered of one roster agent before its state is
// derived. A surface fills what it reads; a field it leaves is unread.
type Agent struct {
	// Binding is its binding, nil for none, and BindingErr why it could
	// not be read.
	Binding    *bound.Binding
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
	Hook *state.HookReading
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
	state.Derived
	// BoundRuns and AdoptedDown are the branches of Drift's fields of those
	// names, and Several more than one record matching.
	BoundRuns, Several, AdoptedDown bool
	// Unended is an agent with no live record whose ledger holds a start
	// and no clean end.
	Unended bool
}

// Derive is a's state, by the state table, among p's records, alive the
// liveness a binding's pid is asked by. Whatever cannot be decided from
// what was read is Unknown with the reason.
func Derive(a Agent, p Project, alive spec.Liveness, d Drift) Answer {
	var ans Answer
	switch n := len(a.Records); {
	case a.BindingErr != nil:
		ans.Derived = state.Derived{State: contract.Unknown, Why: "its binding could not be read: " + a.BindingErr.Error()}
	case n > 1:
		ans.Derived = state.Derived{State: contract.Unknown, Why: fmt.Sprintf("%d sessions match this agent", n)}
		ans.Several = true
	case n == 0 && d.BoundRuns && a.Binding != nil && state.Runs(*a.Binding, alive) != spec.No:
		// A record the runtime could not write or we could not read says
		// nothing of a process that still runs.
		ans.Derived = state.Derived{State: contract.Unknown, Why: fmt.Sprintf("no session record was read, and its bound session %s may still run as pid %d", short(a.Binding.SessionID), *a.Binding.PID)}
		ans.BoundRuns = true
	case n == 0 && p.Unreadable > 0:
		// A record that could not be read could be this agent's.
		count := fmt.Sprintf("%d session records", p.Unreadable)
		if d.Count != nil {
			count = d.Count(p.Unreadable)
		}
		ans.Derived = state.Derived{State: contract.Unknown, Why: count + " here could not be read, and may be this agent's"}
	case n == 1:
		rd := a.Records[0]
		f := state.Facts{Record: &rd, Alive: a.Alive, HasTurn: a.HasTurn, EverRan: spec.Yes, Held: a.Held, Queued: a.Queued, Hook: a.Hook}
		if a.Alive == spec.No && a.LedgerRead {
			// The record outlived its process and says nothing now: the
			// ledger does, as it does for an agent with no record, so a
			// start of the same conversation in flight reads starting
			// and not stopped.
			switch {
			case a.Ran == spec.Yes:
				f.EndedClean = a.Clean
				ans.Unended = a.Clean != spec.Yes
			case d.DeadUnlogged:
				f.EverRan = a.Ran
			}
		}
		ans.Derived = state.Derive(f)
	default:
		ans.Derived, ans.Unended = noRecord(a, d)
	}
	if d.AdoptedDown && ans.State == contract.StoppedUnexpectedly && a.Binding != nil && a.Binding.Source == bound.SourceAdopt {
		// Its person ended it, or it ended where they ran it: either way
		// it is theirs, and the surface says so in the plan's words.
		ans.Derived = state.Derived{State: contract.Exited}
		ans.AdoptedDown = true
	}
	return ans
}

// noRecord is the state of an agent no record speaks for: the ledger
// decides, a start never closed stopped unexpectedly and a close
// exited, unless the binding or the transcripts say it ran before the
// ledger did. Unread, the ledger decides nothing.
func noRecord(a Agent, d Drift) (state.Derived, bool) {
	ever := a.Transcripts
	if d.BindingRan && a.Binding != nil {
		ever = spec.Yes
	}
	f := state.Facts{EverRan: ever, Held: a.Held, Queued: a.Queued}
	if a.LedgerRead {
		switch {
		case a.Ran == spec.Yes:
			f.EverRan, f.EndedClean = spec.Yes, a.Clean
		case a.Ran == spec.No && ever != spec.Yes:
			f.EverRan = spec.No
		}
	}
	if f.EverRan == spec.Yes && f.EndedClean != spec.Yes && a.Untrusted != nil {
		f.Untrusted = a.Untrusted()
	}
	return state.Derive(f), a.LedgerRead && a.Ran == spec.Yes && a.Clean != spec.Yes
}

// Session is the state of a session no agent claims, by its record alone.
func Session(rd spec.SessionRead, alive spec.Tri) state.Derived {
	return state.Derive(state.Facts{Record: &rd, Alive: alive, EverRan: spec.Yes})
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
