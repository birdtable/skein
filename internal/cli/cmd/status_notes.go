package cmd

import (
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/standdown"
)

// withHolders is note with the holder guard's last word added when more than one live
// process holds the session: the agent's state stands, and this names the
// process beside its own, which appends to the same transcript (#315, #327).
func withHolders(note string, reads []spec.SessionRead, session string, bound *bound.Binding, own int) string {
	if session == "" && bound != nil {
		session = bound.SessionID
	}
	n := state.Outside(state.Holders(reads, session, proc.Alive), own)
	if n == "" {
		return note
	}
	return strings.TrimPrefix(note+"; "+n, "; ")
}

// withOutside adds, for an agent whose own process is gone while another
// holds its session, how many notes wait in its inbox and the pid that holds
// them: the same reading the plan's holder guard makes, so status and
// the plan agree. A count or a holder that cannot be read is said, never 0 (R5).
func (sr statusRead) withOutside(note, project, agent string, reads []spec.SessionRead, session string, bound *bound.Binding) string {
	if session == "" && bound != nil {
		session = bound.SessionID
	}
	pid, gone := 0, false
	if bound != nil && bound.PID != nil {
		pid = *bound.PID
		gone = liveness(pid, bound.PIDStart) == spec.No
	}
	others := state.Others(state.Holders(reads, session, liveness), pid, gone)
	if !gone || len(others) == 0 {
		return note
	}
	pids := make([]string, len(others))
	for i, h := range others {
		pids[i] = fmt.Sprint(h.PID)
	}
	held := lifecycle.HeldNotes(sr.dirs, project, agent)
	return strings.TrimPrefix(note+"; "+held+" until the session's holder outside skein, pid "+strings.Join(pids, ", ")+", ends", "; ")
}

// resumedNote is the note naming the session name runs when it is not the
// one its binding records, resumed outside skein, and that session:
// what a stop asks and waits on then is the live one. "" when they agree.
func resumedNote(d paths.Dirs, f *formation.Formation, reads []spec.SessionRead, name, dir string) (string, live) {
	b, err := bound.Read(d, f.Project, name)
	if err != nil || b.SessionID == "" {
		return "", live{}
	}
	l, n, _ := liveOf(d, f, reads, name, dir, b.SessionID)
	if n != 1 || l.Session == b.SessionID {
		return "", live{}
	}
	return resumedOutside(name, l, b.SessionID), l
}

// keepResumed puts a's resumed note back on its note, which the pane's
// reading wrote again (#668's proof: status lost it to "waiting on you").
func keepResumed(a *AgentStatus) {
	if a.resumed != "" && !strings.Contains(a.Note, a.resumed) {
		a.Note = strings.TrimPrefix(a.Note+"; "+a.resumed, "; ")
	}
}

// markAsked notes each running agent asked to stand down whose request no
// hook has read yet: when it was asked, and why it may not have
// been. A request a stop refused, or one already said, is not said again.
func markAsked(f *formation.Formation, r *StatusReport) {
	for i := range r.Agents {
		a := &r.Agents[i]
		if !contract.State(a.State).Running() || strings.Contains(a.Note, "stand-down asked") {
			continue
		}
		rq, err := standdown.Read(r.dirs, f.Project, a.Name)
		if err != nil || standdown.Delivered(r.dirs, f.Project, a.Name, rq) || !standdown.RefusedAt(r.dirs, f.Project, a.Name, rq).IsZero() {
			continue
		}
		a.Note = strings.TrimPrefix(a.Note+"; asked to stand down at "+rq.Asked.Local().Format("15:04")+
			", not delivered yet: no hook of its session has read it (it loads no skein hook, its wake did not fire, or another session runs)", "; ")
	}
}

// markResumed notes on s the resume found for its agent, note, and the
// session l it resumed into; nothing where note is "".
func (s *AgentStatus) markResumed(note string, l live) {
	if note == "" {
		return
	}
	s.resumed, s.Session, s.PID = note, l.Session, l.PID
	s.Note = strings.TrimPrefix(s.Note+"; "+note, "; ")
}

// markAdopted notes that an adopted agent runs without skein's guards, and
// how it gets them back.
func (s *AgentStatus) markAdopted() {
	if s.Adopted {
		s.Note = strings.TrimPrefix(s.Note+"; "+plan.GuardsOff+"; "+plan.GuardsOn, "; ")
	}
}
