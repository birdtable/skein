package hook

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/guard"
)

// shell is a PreToolUse payload of the shell tool tool running cmd: Monitor
// and PowerShell take their line in tool_input.command, as Bash does
// (Claude Code 2.1.336).
func shell(tool, cmd string) string {
	return strings.Replace(bash(cmd), `"tool_name":"Bash"`, `"tool_name":"`+tool+`"`, 1)
}

// The gate's one hook entry matches every shell tool, and the hook reads a
// Monitor line as it reads a Bash one, through the roster's [gate]: a push
// through Monitor is refused exactly like one through Bash, and a harmless
// Monitor command passes and reads nothing. A PowerShell line, which skein
// cannot read, is refused by name in any phase, and never passes (R9).
//
// What it costs when this fails: a paused phase's push lands through
// Monitor, which runs a shell command the gate never saw, or a PowerShell
// push lands on Windows, where Claude turns that tool on by default.
func TestTheGateHoldsEveryShellTool(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	if Closed[GuardGate] != guard.ShellTools || guard.ShellTools != "Bash|Monitor|PowerShell" {
		t.Errorf("the gate matches %q", Closed[GuardGate])
	}
	x := newFixture(t, "builder-2", "paused")
	x.run("PreToolUse", GuardGate, shell(guard.MonitorTool, "git push origin main"))
	if r := denied(t, x); !strings.Contains(r, "the phase is paused (acme-12)") || !strings.Contains(r, "Monitor(") {
		t.Errorf("a push through Monitor: %q", r)
	}
	y := newFixture(t, "builder-2", "paused")
	if y.run("PreToolUse", GuardGate, shell(guard.MonitorTool, "tail -f build.log | grep --line-buffered FAIL")); denied(t, y) != "" || y.phase.Calls != 0 || !slices.Equal(y.kinds(), []string{"tool.before"}) {
		t.Errorf("a harmless Monitor command was denied, or read the phase (%d)", y.phase.Calls)
	}
	for _, phase := range []string{"paused", "building"} {
		z := newFixture(t, "builder-2", phase)
		if z.run("PreToolUse", GuardGate, shell(guard.PowerShellTool, "Get-ChildItem")); !strings.Contains(denied(t, z), "skein cannot read a PowerShell line") {
			t.Errorf("%s: a PowerShell line went through: %q", phase, z.out.String())
		}
	}
}
