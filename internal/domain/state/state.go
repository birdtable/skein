// Package state derives each agent's state from what the runtime itself says
// about its sessions, read by the runtime's adapter into the kernel's
// spec.SessionRead. It only reads: nothing here writes a runtime's file, or
// starts, signals or stops a process.
package state

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Facts is everything a state is derived from, for one agent. Each comes from
// a different reader, so each may be unread on its own.
type Facts struct {
	// Record is the session record matched to the agent by folder, nil when
	// none was found.
	Record *spec.SessionRead
	// Alive is whether the record's pid is still the process that wrote it,
	// checked by start time, since a pid can be taken by another process.
	Alive spec.Tri
	// LauncherLive is a launcher entry for the agent with a live process.
	LauncherLive spec.Tri
	// HasTurn is whether the session's transcript holds a turn yet.
	HasTurn spec.Tri
	// StanddownSent is the stand-down command in the transcript.
	StanddownSent spec.Tri
	// EndedClean is whether the transcript ends with a clean stand-down.
	EndedClean spec.Tri
	// Queued is the plan holding the agent back for a guardrail.
	Queued bool
	// Held is a person's stop holding the agent down (the holds table).
	Held bool
	// DoneLogged is a throwaway's stand-down in the reconcile's log.
	Instance, DoneLogged bool
	// Untrusted is the repository root Claude has not trusted, read so in
	// every home, where the agent was started into it and no session record
	// speaks for it: it sits at Claude's trust dialog, which only a person
	// answers. "" when trusted, unread or not asked.
	Untrusted string
	// EverRan is whether the agent's ledger (its binding, the ledger, the
	// spool) and its transcripts hold anything for it: No only when both
	// were read and hold nothing.
	EverRan spec.Tri
	// Hook is the runtime's hook events' last word on the agent's session,
	// nil when they were not read: status's first source, read here and
	// nowhere else, and only of a live record's session.
	Hook *contract.HookReading
}

// The list's background states, and Parked, the note on
// an idle session with no process.
const (
	BgWorking = "working"
	BgBlocked = "blocked"
	BgDone    = "done"
	BgFailed  = "failed"
	BgStopped = "stopped"
	Parked    = "paused"
	// NoPrompt is the note on a session started with no prompt, which has
	// had no turn yet; NoPromptYet is what Claude's list says of one.
	NoPrompt = "no prompt yet"
	// NeedTrust is the note on an agent at Claude's trust dialog: contract's.
	NeedTrust   = contract.NeedTrust
	NoPromptYet = "send a prompt to start"
)

// Derive is the agent's state from what was read, by the state table.
// Whatever cannot be decided from what was read is Unknown with the reason,
// never a guess and never idle.
func Derive(f Facts) contract.Derived {
	if d, ok := hooked(f); ok {
		return d
	}
	d := derive(f)
	if r := f.Record; r != nil && r.Err == nil && d.State != contract.Unknown && (f.Alive == spec.Yes || r.Record.BgState != "") {
		d.Source = r.Source
		if d.State == contract.WaitingOnYou && workedSince(r.Record, f.Hook) {
			// A tool ran after the list or the record set its wait, so
			// whatever it waited on was answered, or was a subagent's, and
			// the session works: that wait says nothing now.
			d = contract.Derived{State: contract.Working, Source: contract.SourceHook}
		}
	}
	return d
}

// workedSince is whether the session's last tool event, by its hook reading
// h, came after r set its wait. A wait that does not say when, or a reading
// of another session, says no.
func workedSince(r spec.Session, h *contract.HookReading) bool {
	since := r.Since()
	return h != nil && h.Session == r.SessionID && !since.IsZero() && h.Tool.After(since)
}

// NoWord is why an agent is unknown where nothing read says how, or whether,
// it last ran.
const NoWord = "no live session record, and its transcript was not read"

func derive(f Facts) contract.Derived {
	if r := f.Record; r != nil && r.Err == nil && r.Record.BgState != "" {
		if d, ok := background(r.Record, f); ok {
			return d
		}
	}
	if r := f.Record; r != nil {
		if r.Err != nil {
			return contract.Derived{State: contract.Unknown, Why: fmt.Sprintf("the session record could not be read: %v", r.Err)}
		}
		switch f.Alive {
		case spec.Unread:
			return contract.Derived{State: contract.Unknown, Why: "could not tell whether the session's process is still the one that wrote its record"}
		case spec.Yes:
			return live(r.Record, f)
		}
		// No: the record outlived its process, so it says nothing now.
	}
	switch {
	case f.Instance && f.DoneLogged:
		return contract.Derived{State: contract.Done}
	case f.LauncherLive == spec.Yes:
		return contract.Derived{State: contract.Starting}
	case f.Held:
		return contract.Derived{State: contract.Held}
	case f.Queued:
		return contract.Derived{State: contract.Queued}
	}
	if f.Untrusted != "" && f.EverRan != spec.No && f.EndedClean != spec.Yes {
		return contract.Derived{State: contract.WaitingOnYou, Note: NeedTrust + ": " + f.Untrusted}
	}
	switch f.EndedClean {
	case spec.Yes:
		return contract.Derived{State: contract.Exited}
	case spec.No:
		return contract.Derived{State: contract.StoppedUnexpectedly}
	}
	if f.EverRan == spec.No {
		return contract.Derived{State: contract.NotStarted}
	}
	return contract.Derived{State: contract.Unknown, Why: NoWord}
}

// background is the table for a background session's state, where it
// decides before the process table does. false is "read the rest".
func background(r spec.Session, f Facts) (contract.Derived, bool) {
	switch r.BgState {
	case BgFailed:
		return contract.Derived{State: contract.StoppedUnexpectedly}, true
	case BgStopped:
		if f.EndedClean == spec.Yes {
			return contract.Derived{State: contract.Exited}, true
		}
		return contract.Derived{State: contract.StoppedUnexpectedly, Note: "stopped outside skein"}, true
	case BgBlocked:
		// A session started with no prompt is blocked on its first one
		// ("idle — send a prompt to start"): that is an idle agent with
		// nothing to do yet, never one waiting on a person.
		if f.HasTurn == spec.No || strings.Contains(r.WaitingFor, NoPromptYet) {
			return contract.Derived{State: contract.Idle, Note: NoPrompt}, true
		}
		return contract.Derived{State: contract.WaitingOnYou, Note: r.WaitingFor}, true
	case BgDone:
		if r.PID <= 0 {
			return contract.Derived{State: contract.Idle, Note: Parked}, true
		}
		return contract.Derived{}, false
	case BgWorking:
		return contract.Derived{}, false
	}
	return contract.Derived{State: contract.Unknown, Why: fmt.Sprintf("the session list says state %q, which skein does not know", r.BgState)}, true
}

func live(r spec.Session, f Facts) contract.Derived {
	if f.StanddownSent == spec.Yes {
		return contract.Derived{State: contract.StandingDown}
	}
	switch r.Status {
	case spec.StatusBusy:
		return contract.Derived{State: contract.Working}
	case spec.StatusWaiting:
		return contract.Derived{State: contract.WaitingOnYou, Note: r.WaitingFor}
	case spec.StatusIdle:
		if f.HasTurn == spec.No {
			return contract.Derived{State: contract.Starting}
		}
		return contract.Derived{State: contract.Idle}
	case "":
		if r.BgState == BgWorking {
			return contract.Derived{State: contract.Working}
		}
		return contract.Derived{State: contract.Unknown, Why: "the session record holds no status"}
	}
	return contract.Derived{State: contract.Unknown, Why: fmt.Sprintf("the session record says %q, which skein does not know", r.Status)}
}
