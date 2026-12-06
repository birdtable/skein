package state

// The binding: which session an agent is, written by the SessionStart hook
// into skein's own state folder, never into the worktree. It is the one way to find
// an agent that works for every launcher. Its file is facts/binding's, read
// and written through app/bound; the rules on its value are here.

import "github.com/birdtable/skein/internal/kernel/spec"

// A Binding is agents/<agent>/session.json, the value spec holds for
// every layer.
type Binding = spec.Binding

// ErrNoBinding is an agent whose binding is not there: read, and empty.
var ErrNoBinding = spec.ErrNoBinding

// SourceAdopt is the binding's source for a session adopt bound, where
// SessionStart's are Claude's own.
const SourceAdopt = "adopt"

// Runs is whether b's process still runs, by alive: its pid, the process
// that started when b says. Unread is never read as no. A binding with
// no pid names no process, and is No.
func Runs(b Binding, alive spec.Liveness) spec.Tri {
	if b.PID == nil || *b.PID <= 0 {
		return spec.No
	}
	return alive(*b.PID, b.PIDStart)
}

// Kept is whether b outlasts a SessionStart in process pid. A binding adopt
// wrote belongs to whoever adopted the session, so while its process may
// still run, another process that starts or resumes a session as the same
// agent does not take it over (a resume of its conversation elsewhere).
func Kept(b Binding, pid int, alive spec.Liveness) bool {
	if b.Source != SourceAdopt || b.PID == nil || *b.PID == pid {
		return false
	}
	return Runs(b, alive) != spec.No
}
