package watch

// A path skein clear refused: the agent named something outside its own
// scratch and worktree, or that git tracks, and nothing was removed. Its
// lead is told once, with each path and why, so the agent is told another
// route; a person is not, since an agent's cleanup is its lead's business.

import (
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ClearRefused is a refused skein clear's finding.
const ClearRefused = "was refused a removal"

// clearFindings are a's refused removals among events, one finding each,
// dated when it was refused. An agent the operator leads has no lead to
// tell, and none is made.
func clearFindings(a Agent, events []spec.SpoolEvent) []Finding {
	if a.Parent == "" || a.Parent == formation.Operator {
		return nil
	}
	var out []Finding
	for _, e := range events {
		if e.Agent != a.Name || e.Kind != spec.SpoolGuardDecision || e.Str("guard") != spec.GuardClearName || e.Str("decision") != spec.DecisionDeny {
			continue
		}
		why := e.Str("reason")
		if why == "" {
			why = "the refusal was not in the payload"
		}
		out = append(out, Finding{Agent: a.Name, Kind: ClearRefused, Since: e.TS, Lead: a.Parent, Detail: why})
	}
	return out
}
