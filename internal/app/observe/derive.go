package observe

import (
	"fmt"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/domain/words"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Derive is a's state, by the state table, among p's records, alive the
// liveness a binding's pid is asked by. Whatever cannot be decided from
// what was read is Unknown with the reason. A binding that could not be
// read, as with the Engine down, leaves the state to the one record its
// folder matched, the note saying the binding's fields are unread; with no
// such record it is Unknown.
func Derive(a observed.Agent, p observed.Project, alive spec.Liveness, d observed.Drift) observed.Answer {
	var ans observed.Answer
	switch n := len(a.Records); {
	case a.BindingErr != nil && n != 1:
		ans.Derived = contract.Derived{State: contract.Unknown, Why: "its binding could not be read: " + a.BindingErr.Error()}
	case n > 1:
		ans.Derived = contract.Derived{State: contract.Unknown, Why: fmt.Sprintf("%d sessions match this agent", n)}
		ans.Several = true
	case n == 0 && a.Binding != nil && state.Runs(*a.Binding, alive) != spec.No:
		// A record the runtime could not write or we could not read says
		// nothing of a process that still runs, and the ledger's last line
		// is no word on it either (R5).
		ans.Derived = contract.Derived{State: contract.Unknown, Why: fmt.Sprintf("no session record was read, and its bound session %s may still run as pid %d", short(a.Binding.SessionID), *a.Binding.PID)}
		ans.BoundRuns = true
	case n == 0 && p.Unreadable > 0:
		// A record that could not be read could be this agent's.
		ans.Derived = contract.Derived{State: contract.Unknown, Why: words.RecordsUnread(p.Unreadable)}
	case n == 1:
		rd := a.Records[0]
		f := state.Facts{Record: &rd, Alive: a.Alive, HasTurn: a.HasTurn, EverRan: spec.Yes, Held: a.Held, Queued: a.Queued, Hook: a.Hook}
		if a.Alive == spec.No && a.LedgerRead {
			// The record outlived its process and says nothing now: the
			// ledger does, as it does for an agent with no record, so a
			// start of the same conversation in flight reads starting
			// and not stopped. The record is of a run, so a ledger with no
			// start of it leaves how it ended unknown, never not started.
			if a.Ran == spec.Yes {
				f.EndedClean = a.Clean
				ans.Unended = a.Clean != spec.Yes
			}
		}
		ans.Derived = state.Derive(f)
		if a.Alive == spec.No && ans.State == contract.Unknown && ans.Why == state.NoWord {
			ans.Why = "its last session has ended, and " + words.EndUnread(a.LedgerRead, a.LedgerErr)
			ans.Gone = a.BindingErr == nil && (a.Binding == nil || state.Runs(*a.Binding, alive) == spec.No)
		}
		if a.BindingErr != nil {
			ans.Note = joinNote(ans.Note, "its binding could not be read, so its run, step and account are unread: "+a.BindingErr.Error())
		}
	default:
		ans = noRecord(a)
	}
	if d.AdoptedDown && ans.State == contract.StoppedUnexpectedly && a.Binding != nil && a.Binding.Source == state.SourceAdopt {
		// Its person ended it, or it ended where they ran it: either way
		// it is theirs, and the surface says so in the plan's words.
		ans.Derived = contract.Derived{State: contract.Exited}
		ans.AdoptedDown = true
	}
	return ans
}

// noRecord is the state of an agent no record speaks for: the ledger
// decides, a start never closed stopped unexpectedly and a close
// exited, unless the binding or the transcripts say it ran before the
// ledger did. Unread, the ledger decides nothing. Only a start the ledger
// holds open may wait at the trust dialog.
func noRecord(a observed.Agent) observed.Answer {
	ever := a.Transcripts
	if a.Binding != nil {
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
	ans := observed.Answer{Unended: a.LedgerRead && a.Ran == spec.Yes && a.Clean != spec.Yes}
	if ans.Unended && a.Untrusted != nil {
		f.Untrusted = a.Untrusted()
	}
	ans.Derived = state.Derive(f)
	if ans.State != contract.Unknown || ans.Why != state.NoWord {
		return ans
	}
	switch {
	case ever == spec.Yes:
		ans.Why, ans.Gone = "no live session, and "+words.EndUnread(a.LedgerRead, a.LedgerErr), true
	case a.TranscriptsWhy != "":
		ans.Why = a.TranscriptsWhy
	}
	return ans
}

// Session is the state of a session no agent claims, by its record alone.
func Session(rd spec.SessionRead, alive spec.Tri) contract.Derived {
	return state.Derive(state.Facts{Record: &rd, Alive: alive, EverRan: spec.Yes})
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// joinNote is note with more after it, either alone where the other is "".
func joinNote(note, more string) string {
	if note == "" {
		return more
	}
	return note + "; " + more
}
