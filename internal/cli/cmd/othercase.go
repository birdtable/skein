package cmd

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// otherCase is why nothing of agent's may be deleted though none of its own
// sessions runs: a session of no agent's that runs, or may, in its folder
// written in another letter case; "" for none. Only what deletes or archives
// asks it: to a start and to status the session is no agent's.
func otherCase(agent string, cands []contract.Candidate, reads []spec.SessionRead) string {
	i := slices.IndexFunc(cands, func(c contract.Candidate) bool { return c.Agent == agent })
	if i < 0 {
		return ""
	}
	for _, rd := range observe.Match(reads, cands).Unmatched {
		r := rd.Record
		if rd.Err != nil || !state.OtherCase(r.Cwd, cands[i].Dir) {
			continue
		}
		does := "runs"
		switch observe.Alive(rd, liveness) {
		case spec.No:
			continue
		case spec.Unread:
			does = "may run"
		case spec.Yes: // as said
		}
		return fmt.Sprintf("session %s (pid %d) %s in %s, which is %s's folder but for letter case",
			ui.Name(cmp.Or(r.Name, r.SessionID, "with no name")), r.PID, does, ui.Name(r.Cwd), agent)
	}
	return ""
}
