package statusread

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// withHolders is note with the holder guard's last word added when more than one live
// process holds the session: the agent's state stands, and this names the
// process beside its own, which appends to the same transcript (#315, #327).
func (r Reader) withHolders(note string, reads []spec.SessionRead, session string, bound *state.Binding, own int) string {
	if session == "" && bound != nil {
		session = bound.SessionID
	}
	n := contract.Outside(state.Holders(reads, session, r.Holder), own)
	if n == "" {
		return note
	}
	return strings.TrimPrefix(note+"; "+n, "; ")
}

// withOutside adds, for an agent whose own process is gone while another
// holds its session, how many notes wait in its inbox and the pid that holds
// them: the same reading the plan's holder guard makes, so status and
// the plan agree. A count or a holder that cannot be read is said, never 0 (R5).
func (r Reader) withOutside(note, agent string, reads []spec.SessionRead, session string, bound *state.Binding) string {
	if session == "" && bound != nil {
		session = bound.SessionID
	}
	pid, gone := 0, false
	if bound != nil && bound.PID != nil {
		pid = *bound.PID
		gone = r.Alive(pid, bound.PIDStart) == spec.No
	}
	others := contract.Others(state.Holders(reads, session, r.Alive), pid, gone)
	if !gone || len(others) == 0 {
		return note
	}
	pids := make([]string, len(others))
	for i, h := range others {
		pids[i] = fmt.Sprint(h.PID)
	}
	held := lifecycle.HeldNotes(r.Dirs, r.Project, agent)
	return strings.TrimPrefix(note+"; "+held+" until the session's holder outside skein, pid "+strings.Join(pids, ", ")+", ends", "; ")
}

// resumedNote is the note naming the session name runs when it is not the
// one its binding records, resumed outside skein, and that session:
// what a stop asks and waits on then is the live one. "" when they agree.
func (r Reader) resumedNote(ctx context.Context, reads []spec.SessionRead, name, dir string) (string, Live) {
	b, err := bound.Read(ctx, r.Dirs, r.Project, name)
	if err != nil || b.SessionID == "" {
		return "", Live{}
	}
	l, n, _ := r.LiveOf(ctx, reads, name, dir, b.SessionID)
	if n != 1 || l.Session == b.SessionID {
		return "", Live{}
	}
	return ResumedOutside(name, l, b.SessionID), l
}

// markResumed notes on a the resume found for its agent, note, and the
// session l it resumed into; nothing where note is "".
func (a *Agent) markResumed(note string, l Live) {
	if note == "" {
		return
	}
	a.Resumed, a.Session, a.PID = note, l.Session, l.PID
	a.Note = strings.TrimPrefix(a.Note+"; "+note, "; ")
}

// markAdopted notes that an adopted agent runs without skein's guards, and
// how it gets them back.
func (a *Agent) markAdopted(w Words) {
	if a.Adopted {
		a.Note = strings.TrimPrefix(a.Note+"; "+w.GuardsOff+"; "+w.GuardsOn, "; ")
	}
}
