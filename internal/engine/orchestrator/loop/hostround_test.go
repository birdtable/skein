package loop_test

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/plan"
)

// What it costs when this fails: the Host holds a start it can do nothing
// about, or does not hold one that waits for its machine.
func TestOnlyWhatTheMachineLacksIsWaitedFor(t *testing.T) {
	t.Parallel()
	queued := func(agent, by string) plan.Action { return plan.Action{Agent: agent, Do: plan.Queued, Guard: by} }
	for name, tc := range map[string]struct {
		actions []plan.Action
		want    []string
	}{
		"a full machine, and those behind it": {[]plan.Action{queued("a", guard.NameMachine), queued("b", "queue")}, []string{"a place", "b place"}},
		"memory":                              {[]plan.Action{queued("a", guard.NameMemory)}, []string{"a memory"}},
		"an account":                          {[]plan.Action{queued("a", guard.NameAccount)}, []string{"a login"}},
		"the fleet's cap, and those behind":   {[]plan.Action{queued("a", guard.NameCap), queued("b", "queue")}, []string{"a ", "b "}},
		"a parent, a start and one left alone": {[]plan.Action{{Agent: "a", Do: plan.Wait}, {Agent: "b", Do: plan.Start},
			{Agent: "c", Do: plan.Leave}}, []string{"a ", "b started"}},
	} {
		var got []string
		for _, s := range loop.HostRoundOf(plan.Plan{Project: "acme", Actions: tc.actions}).Starts {
			if s.Started {
				got = append(got, s.Agent+" started")
				continue
			}
			got = append(got, s.Agent+" "+s.WaitsFor)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
