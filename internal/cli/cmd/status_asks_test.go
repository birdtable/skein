package cmd

import (
	"fmt"
	"testing"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// askAllocs is what building the contexts asks of n agents, each with a
// session and a binding, allocates, for each agent.
func askAllocs(n int) float64 {
	r := &StatusReport{}
	var cands []contract.Candidate
	for i := range n {
		name := fmt.Sprintf("agent-%03d", i)
		r.Agents = append(r.Agents, AgentStatus{Name: name, Session: fmt.Sprintf("s-%d", i)})
		cands = append(cands, contract.Candidate{Agent: name, Dir: "/w/" + name, Binding: &spec.Binding{SessionID: fmt.Sprintf("b-%d", i)}})
	}
	a := testing.AllocsPerRun(5, func() { _ = contextAsks(r, cands, map[string]statusread.ContextLimit{}) })
	return a / float64(n)
}

// The contexts asks cost each agent as many allocations at 40 agents as at
// 10, within a fifth: the sessions are indexed once, not rebuilt for each
// agent, so the count grows with the roster and not with its square. The
// ids each ask holds are still the roster's, which is the ask's shape.
//
// What it costs when this fails: status allocates for each agent in
// proportion to the roster, and a fleet of forty pays four times what ten
// does for each of its agents.
func TestTheContextsAsksCostEachAgentTheSameAtAnyRoster(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics under a parallel test
	few, many := askAllocs(10), askAllocs(40)
	t.Logf("allocations for each agent: %.1f at 10 agents, %.1f at 40, %.2f times, %.1f at 160", few, many, many/few, askAllocs(160))
	if many/few > 1.2 {
		t.Errorf("an ask costs %.1f allocations at 40 agents, %.2f times the %.1f at 10, want at most 1.2", many, many/few, few)
	}
}
