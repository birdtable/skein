package cmd

import (
	"strings"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/standdown"
)

// reader is the Host's reader of project's agents, over this machine.
func reader(d paths.Dirs, project string) statusread.Reader {
	return statusread.Reader{Dirs: d, Project: project, Alive: liveness, Holder: proc.Alive, Now: fleetNow}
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

// markWaiting counts each agent's notes waiting in its inbox, not read yet,
// and says why where the inbox could not be read.
func markWaiting(f *formation.Formation, r *StatusReport) {
	for i := range r.Agents {
		a := &r.Agents[i]
		n, err := inbox.Pending(r.dirs, f.Project, a.Name)
		if err != nil {
			a.WaitingUnread = err.Error()
			continue
		}
		a.Waiting = n
	}
}
