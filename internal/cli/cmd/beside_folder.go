package cmd

import (
	"cmp"
	"context"
	"fmt"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// besideIn names the first session, not agent's own, that runs, or may, in
// agent's folder or below it, and counts the rest; "" for none. What deletes
// or archives keeps the agent's files for it, and a start says it.
func besideIn(agent string, cands []contract.Candidate, reads []spec.SessionRead) string {
	in := observe.BesideIn(agent, reads, cands, liveness)
	if len(in) == 0 {
		return ""
	}
	r, does := in[0].Session, "runs"
	if in[0].Runs == spec.Unread {
		does = "may run"
	}
	line := fmt.Sprintf("session %s (pid %d) %s in %s, within %s's folder",
		ui.Name(cmp.Or(r.Name, r.SessionID, "with no name")), r.PID, does, ui.Name(cmp.Or(r.Cwd, "a folder its record does not name")), agent)
	if more := len(in) - 1; more > 0 {
		line += fmt.Sprintf(", and %d more", more)
	}
	return line
}

// beside says, a line an agent, which start of p works beside a session that
// is not the agent's own. A start deletes nothing, so it goes ahead.
func (fl *crew) beside(ctx context.Context, p plan.Plan) []string {
	var out []string
	var cands []contract.Candidate
	for _, a := range p.Actions {
		if !a.Starts() {
			continue
		}
		if cands == nil {
			cands, _ = candidates(ctx, fl.Dirs, fl.Roster)
		}
		if line := besideIn(a.Agent, cands, fl.Reads); line != "" {
			out = append(out, a.Agent+" starts beside another session: "+line)
		}
	}
	return out
}
