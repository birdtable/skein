package cmd

// What needs a person, as skein agent, fleet show and their --json say it: each
// agent marked by contract.NeedFor and the fleet counted by contract.Tally,
// the rule the view, the report and the count lines read.

import (
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/app/observe"
	guardcontract "github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// stalledRead reads the stalled job slots and holdsRead the holds on starts; a
// test sets them.
var (
	stalledRead = jobs.StalledRead //nolint:gochecknoglobals // a seam the tests set
	holdsRead   = observe.Holds    //nolint:gochecknoglobals // a seam the tests set
)

// seenOf is agents as contract.NeedFor and contract.Tally read them: a queued
// one with the guard that holds its start, left out where the ledger is
// unread, and one holding a stalled job slot.
func seenOf(d paths.Dirs, project string, agents []AgentStatus) []contract.Seen {
	seen, _ := seenWith(d, project, agents)
	return seen
}

// seenWith is seenOf, with each thing it could not read, so no agent's mark
// being absent reads as none needed (R5).
func seenWith(d paths.Dirs, project string, agents []AgentStatus) ([]contract.Seen, []string) {
	holding, err := holdsRead(d, project)
	return seenHeld(d, project, agents, holding, err)
}

// seenHeld is seenWith with the holds on starts read already, err where they
// could not be.
func seenHeld(d paths.Dirs, project string, agents []AgentStatus, holding func(agent string) (string, bool), err error) ([]contract.Seen, []string) {
	var unread []string
	if err != nil {
		unread = append(unread, "the guards that hold a start: "+err.Error())
	}
	mc, _ := machineConfig(d) //nolint:errcheck // no machine.toml: the defaults, and no slots
	slots, _, why := stalledRead(d, project, mc.Jobs, fleetNow())
	if why != "" {
		unread = append(unread, "the job slots: "+why)
	}
	out := make([]contract.Seen, 0, len(agents))
	for _, a := range agents {
		s := contract.Seen{State: contract.State(a.State), WaitingFor: a.Note}
		if s.State == contract.Queued && err == nil {
			if reason, ok := holding(a.Name); ok {
				s.HeldBy = guardcontract.HoldGuard(reason)
			}
		}
		for _, slot := range slots {
			s.Stalled = s.Stalled || slot.Holder.Project == project && slot.Holder.Agent == a.Name
		}
		out = append(out, s)
	}
	return out, unread
}

// countNeeds is r's agents counted, the Engine among what needs a person where
// it is down and something needs it: the one count status says and each fleet's
// count line is, so the two agree. It marks each agent with its need and returns
// what could not be read.
func (r *StatusReport) countNeeds(d paths.Dirs) (contract.Count, []string) {
	seen, unread := seenWith(d, r.Project, r.Agents)
	for i, s := range seen {
		need, _ := contract.NeedFor(s)
		r.Agents[i].Needs = string(need)
	}
	down := r.needsEngine() && (slices.ContainsFunc(r.Unread, engineDownIn) ||
		slices.ContainsFunc(r.Agents, func(a AgentStatus) bool { return engineDownIn(a.Why) || engineDownIn(a.Note) }))
	return contract.Tally(seen, down), unread
}

// markNeeds says on each of r's agents what it needs of a person, and on r how
// many need one and what was not read. Read at each ask, so a kept reading
// never says an old need.
func (r *StatusReport) markNeeds(d paths.Dirs) {
	count, unread := r.countNeeds(d)
	r.NeedsYou, r.Unread = count.NeedsYou, append(r.Unread, unread...)
}

// needText is the end of an agent's line where it needs a person, "" where not.
func (a AgentStatus) needText() string {
	if a.Needs == "" {
		return ""
	}
	return strings.Join([]string{"needs you:", a.Needs}, " ")
}
