package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A call the machine killed before the fake logged it, or one skein held back, is an edge
// with no logged call, so a failed edge that timed out or was cancelled lifts no upper bound;
// any other edge with no logged call is still a fault, and so is a logged call with no edge.
//
// What it costs when this fails: TestEveryFakeCallIsAnEdge goes red on a loaded runner
// for a call that never reached its fake, or goes green for an edge nothing called.
func TestEdgeFaultsLetOnlyATimedOutEdgeHaveNoLoggedCall(t *testing.T) {
	t.Parallel()
	sum := func(o spec.Outcome, n int, reason ...string) []spec.EventSum {
		return []spec.EventSum{{Adapter: "runtime", Op: "claude.detect", Outcome: o, Count: n, Reason: strings.Join(reason, "")}}
	}
	one := fakeCalls{claude: []string{"default --version"}}
	for _, c := range []struct {
		name   string
		sums   []spec.EventSum
		faults bool
	}{
		{"one call, one ok edge", sum(spec.OutcomeOK, 1), false},
		{"a second edge ran past its deadline before the fake logged it", append(sum(spec.OutcomeOK, 1), sum(spec.OutcomeFailed, 1, "timeout")...), false},
		{"a second edge was cancelled", append(sum(spec.OutcomeOK, 1), sum(spec.OutcomeFailed, 1, "canceled")...), false},
		{"a second edge failed for another reason, and no call logged it", append(sum(spec.OutcomeOK, 1), sum(spec.OutcomeFailed, 1, "error")...), true},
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
