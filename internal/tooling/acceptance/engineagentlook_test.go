package acceptance

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// An agent reads the Engine's state with bare `skein engine`, as a person
// does, and the commands that change the Engine stay a person's: an
// agent's restart is refused, saying so.
//
// What it costs when this fails: the hub can't see how the Engine is doing
// at any point, or an agent restarts the Engine under every fleet.
func TestAnAgentReadsTheEnginesStateAndCannotRestartIt(t *testing.T) {
	t.Parallel()
	_, env, run := fleetMachine(t)
	env["SKEIN_AGENT"] = "hub"
	for _, args := range [][]string{{"engine"}, {"engine", "--json"}} {
		r := run(args...)
		if r.Code != 0 || strings.Contains(r.Out(), "is an agent") || !strings.Contains(r.Out(), "answer") {
			t.Errorf("skein %s: exit %d, want the Engine's state, not a refusal:\n%s", strings.Join(args, " "), r.Code, r.Out())
		}
	}
	r := run("engine", "restart", "--apply")
	if r.Code != ending.Code(ending.Refused) || !strings.Contains(r.Out(), "hub is an agent, and only a person runs the Engine") {
		t.Errorf("an agent's restart: exit %d, want it refused:\n%s", r.Code, r.Out())
	}
}
