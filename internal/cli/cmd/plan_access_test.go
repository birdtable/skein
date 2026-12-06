package cmd

import (
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/plan"
)

// #2489 (G-603): a missing login that holds back ten starts is printed once,
// at the plan's top, in the finding's own words, and each of the ten starts
// points to it by its id; a block that is no access finding still folds into
// one line. The golden holds the whole plan as a person reads it.
//
// What it costs when this fails: the plan prints the same finding once per
// agent, a hundred times for a hundred, or words a start's refusal apart
// from the line doctor prints, and the operator mends the wrong thing.
func TestPlanPrintsAnAccessFindingOnceAndEachStartPointsToIt(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's streams
	const (
		id   = "git: me/acme"
		line = id + ": no access (ls-remote: Authentication failed); where it's set: the machine's git credential helper (osxkeychain) for github.com"
		dirs = "agents folder: not writable: nothing starts there"
	)
	p := plan.Plan{Project: "acme"}
	for i := 1; i <= 10; i++ {
		p.Actions = append(p.Actions, plan.Action{Do: plan.Blocked, Agent: fmt.Sprintf("builder-%d", i), Kind: "builder", Reason: line, Finding: id})
	}
	for _, name := range []string{"reviewer-1", "reviewer-2"} {
		p.Actions = append(p.Actions, plan.Action{Do: plan.Blocked, Agent: name, Kind: "reviewer", Reason: dirs})
	}
	out, _ := capture(t, func() int { printPlan(p); return 0 })
	if n := strings.Count(out, line); n != 1 {
		t.Errorf("the finding is printed %d times, want once:\n%s", n, out)
	}
	if n := strings.Count(out, "see "+id); n != 10 {
		t.Errorf("%d starts point to the finding, want 10:\n%s", n, out)
	}
	if !strings.HasPrefix(strings.TrimSpace(strings.SplitN(out, "\n", 3)[1]), "finding") {
		t.Errorf("the finding is not the plan's first line after its counts:\n%s", out)
	}
	if strings.Count(out, dirs) != 1 || !strings.Contains(out, "(2 folded)") {
		t.Errorf("a block that is no finding is not one folded line:\n%s", out)
	}
	golden(t, "plan_access.golden", out)
}
