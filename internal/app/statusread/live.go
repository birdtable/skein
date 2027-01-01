package statusread

import (
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Live is a session that runs now, as the runtime's own list and the
// process table read it.
type Live struct {
	Session, ProcStart string
	PID                int
	State              contract.State
	// Status is the state as the runtime wrote it, for a state skein's own
	// reading leaves unknown.
	Status string
}

// LiveOf is name's session that runs now, tied to it by its binding or its
// start, never by its folder alone: the session recorded, the binding's or
// the id skein minted, or a session in the binding's own process (its pid,
// started when the binding says, as a binding matches a record), resumed
// there by hand. n is how many run so; more than one is said, never guessed
// between. folder are the sessions that run in name's folder dir tied to it
// by nothing else, a person's or another's, which a stop names and never
// asks or closes through (the folder fallback once took a
// person's session). With dir "" they are not looked for, and of the sessions
// tied to none no process is asked, which costs a file read each.
func (r Reader) LiveOf(ctx context.Context, reads []spec.SessionRead, name, dir, recorded string) (l Live, n int, folder []Live) {
	b, berr := bound.Read(ctx, r.Dirs, r.Project, name)
	for _, rd := range reads {
		s := rd.Record
		if rd.Err != nil || s.SessionID == "" {
			continue
		}
		tied := s.SessionID == recorded || (berr == nil && b.SessionID != "" && s.SessionID == b.SessionID) || (berr == nil && sameProcess(b, s))
		if !tied && dir == "" {
			continue
		}
		alive := observe.Alive(rd, r.Alive)
		if alive != spec.Yes {
			continue
		}
		got := Live{Session: s.SessionID, ProcStart: s.ProcStart, PID: s.PID, State: observe.Session(rd, alive).State, Status: s.Status}
		switch {
		case tied:
			n++
			l = got
		case s.Cwd != "" && state.Within(s.Cwd, dir, spec.WiredSameFolder()):
			folder = append(folder, got)
		}
	}
	if n != 1 {
		return Live{}, n, folder
	}
	return l, 1, folder
}

// sameProcess is whether the binding's process is r's: the same pid,
// started at the same time, so a pid the system gave another process since
// is not read as the agent's (as a binding matches a record).
func sameProcess(b bound.Binding, r spec.Session) bool {
	return b.PID != nil && *b.PID == r.PID && r.PID > 0 && b.PIDStart != "" &&
		spec.SameProcStart(b.PIDStart, r.ProcStart)
}

// ResumedOutside is the line naming a live session that is not the one
// skein recorded for name.
func ResumedOutside(name string, l Live, recorded string) string {
	return fmt.Sprintf("%s runs session %s (pid %d), not the recorded %s: it was resumed outside skein", name, ShortID(l.Session), l.PID, ShortID(recorded))
}

// ShortID is a session id as the plan shows it: its first eight.
func ShortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
