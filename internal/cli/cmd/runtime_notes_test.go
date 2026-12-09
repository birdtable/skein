package cmd

import (
	"fmt"
	"strings"
	"testing"
)

// A plan for a claude agent says what claude is not known to do whole:
// messaging partial, and a shared MCP server off.
//
// What it costs when this fails: a person starts agents that message each
// other mid-turn, or share one MCP server, on a runtime that is not known to
// carry either, with nothing said.
func TestPlanSaysWhatTheRuntimeIsNotKnownToDo(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	dryRun(t, true)
	out, _ := capture(t, func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) })
	for _, want := range []string{"note: claude: messaging is partial: ", "note: claude: a shared MCP server is off: "} {
		if !strings.Contains(out, want) {
			t.Errorf("the plan does not say %q:\n%s", want, out)
		}
	}
}
