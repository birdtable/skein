package acceptance

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A call the machine killed before the fake logged it, or one skein held back, is an edge
// with no logged call, so an edge that did not answer lifts no upper bound; an edge that
// answered with no logged call is still a fault, and so is a logged call with no edge.
//
// What it costs when this fails: TestEveryFakeCallIsAnEdge goes red on a loaded runner
// for a call that never reached its fake, or goes green for an edge nothing called.
func TestEdgeFaultsLetAnEdgeThatDidNotAnswerHaveNoLoggedCall(t *testing.T) {
	t.Parallel()
	sum := func(o spec.Outcome, n int) []spec.EventSum {
		return []spec.EventSum{{Adapter: "runtime", Op: "claude.detect", Outcome: o, Count: n}}
	}
	one := fakeCalls{claude: []string{"default --version"}}
	for _, c := range []struct {
		name   string
		sums   []spec.EventSum
		faults bool
	}{
		{"one call, one ok edge", sum(spec.OutcomeOK, 1), false},
		{"a second edge failed before the fake logged it", append(sum(spec.OutcomeOK, 1), sum(spec.OutcomeFailed, 1)...), false},
		{"a second edge was refused", append(sum(spec.OutcomeOK, 1), sum(spec.OutcomeRefused, 1)...), false},
		{"a second edge answered, and no call logged it", sum(spec.OutcomeOK, 2), true},
		{"a logged call and only a refused edge", sum(spec.OutcomeRefused, 1), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := edgeFaults(one, one, c.sums)
			if (len(got) > 0) != c.faults {
				t.Fatalf("faults %v, want faults: %v", got, c.faults)
			}
		})
	}
}
