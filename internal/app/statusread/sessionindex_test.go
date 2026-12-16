package statusread

import (
	"fmt"
	"maps"
	"testing"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// fleetOf is n agents, each with a session record and a bound candidate, two
// of them sharing a session as agents that share a folder do.
func fleetOf(n int) (map[string]string, []contract.Candidate) {
	sessions := map[string]string{}
	var cands []contract.Candidate
	for i := range n {
		name := fmt.Sprintf("builder-%d", i)
		sessions[name] = fmt.Sprintf("s-%d", i)
		cands = append(cands, contract.Candidate{Agent: name, Binding: &spec.Binding{SessionID: fmt.Sprintf("b-%d", i)}})
	}
	cands = append(cands, contract.Candidate{Agent: "builder-1", Binding: &spec.Binding{SessionID: "s-0"}})
	return sessions, cands
}

// othersByRebuild is Others as it was: every call rebuilt both walks.
func othersByRebuild(sessions map[string]string, cands []contract.Candidate, name string) map[string]bool {
	out := map[string]bool{}
	for agent, s := range sessions {
		if agent != name && s != "" {
			out[s] = true
		}
	}
	for _, c := range cands {
		if c.Agent != name && c.Binding != nil && c.Binding.SessionID != "" {
			out[c.Binding.SessionID] = true
		}
	}
	return out
}

// The index gives each agent the sessions the rebuild gave it, a session two
// agents hold included.
//
// What it costs when this fails: an agent's context read takes another
// agent's session as its own, or leaves one out.
func TestTheSessionIndexHoldsWhatTheRebuildHeld(t *testing.T) {
	t.Parallel()
	sessions, cands := fleetOf(6)
	x := NewSessionIndex(sessions, cands)
	for name := range sessions {
		if got, want := x.Others(name), othersByRebuild(sessions, cands, name); !maps.Equal(got, want) {
			t.Errorf("%s: others %v, want %v", name, got, want)
		}
	}
}

// Indexing 40 agents allocates no more than 4.8 times what 10 do (1.2 of the
// linear 4), where a rebuild for each agent grows with the square.
//
// What it costs when this fails: a round's allocation grows faster than the
// roster, and the budget's ratio of 10 agents to 40 goes over its limit.
func TestTheSessionIndexGrowsWithTheRoster(t *testing.T) { //nolint:paralleltest // testing.AllocsPerRun panics under a parallel test
	small, smallC := fleetOf(10)
	large, largeC := fleetOf(40)
	allocs := func(s map[string]string, c []contract.Candidate) float64 {
		return testing.AllocsPerRun(20, func() {
			x := NewSessionIndex(s, c)
			for name := range s {
				_ = x.holder[name]
			}
		})
	}
	a, b := allocs(small, smallC), allocs(large, largeC)
	t.Logf("allocations to index 10 agents %.0f, 40 agents %.0f, ratio %.2f", a, b, b/a)
	if b/a > 4.8 {
		t.Errorf("indexing 40 agents took %.0f allocations, %.2fx 10's %.0f, want at most 4.8x", b, b/a, a)
	}
}
