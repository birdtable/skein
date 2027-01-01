package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/plan"
)

// A plan says once what it says of each agent alike: the bypass warning, and
// why each is blocked while the Engine does not answer.
//
// What it costs when this fails: the line that needs a person is under a
// screen of one warning said once an agent.
func TestAPlanSaysARepeatedWarningOnce(t *testing.T) { //nolint:paralleltest // capture swaps the process's streams
	const down = "Skein Engine does not answer on its socket"
	p := plan.Plan{Project: "acme"}
	for _, a := range []string{"hub", "builder-1", "builder-2"} {
		p.Actions = append(p.Actions, plan.Action{Agent: a, Do: plan.Blocked, Reason: down})
		p.Warnings = append(p.Warnings, a+" runs in bypassPermissions: no permission prompts")
	}
	out, _ := capture(t, func() int { printPlan(p); return 0 })
	for _, once := range []string{"bypassPermissions", "does not answer"} {
		if n := strings.Count(out, once); n != 1 {
			t.Errorf("%q is said %d times, want once:\n%s", once, n, out)
		}
	}
	if !strings.Contains(out, "builder-2") {
		t.Errorf("the folded lines name no last agent:\n%s", out)
	}
}
