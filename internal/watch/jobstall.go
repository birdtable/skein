package watch

import (
	"fmt"

	formation "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// SlotStalled is the kind of a finding that a slot an agent holds has run
// with no CPU time for its job's stall_after (#396).
const SlotStalled = "slot stalled"

// SlotStallFindings are runs, each a stalled slot (jobs.StalledRuns), as
// findings: each told to its holder's lead, the operator where that is its
// lead, and dated by when its run last
// used CPU time, so a stall is one episode as the notices remember it, and a
// run that works again and then stalls is a new one. A holder the roster
// (agent) does not name is told to no one. Nothing is ended: the holder or
// its lead decides.
func SlotStallFindings(runs []spec.StalledSlot, agent func(name string) (formation.Agent, bool)) []Finding {
	var out []Finding
	for _, r := range runs {
		a, ok := agent(r.Holder.Agent)
		if !ok {
			continue
		}
		lead := a.Parent()
		if lead == formation.Operator {
			lead = ""
		}
		out = append(out, Finding{
			Agent: a.Name, Kind: SlotStalled, Since: r.Holder.Progress, Lead: lead, Operator: lead == "",
			Detail: fmt.Sprintf("%s slot %d, %s, has used no CPU time, and %d wait behind it; nothing was ended: it or its lead decides (skein job stop)",
				r.Queue, r.Holder.Slot, r.Holder.Command, r.Waiting),
		})
	}
	return out
}
