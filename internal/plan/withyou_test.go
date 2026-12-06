package plan

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
)

// An agent idle past its idle_timeout is left alone, with the
// reason, while the operator's focus is on it; the same agent without one is
// stood down as ever (the control).
//
// What it costs when this fails: skein puts down an agent in the middle of a
// conversation with a person, and the answer they waited for is lost.
func TestAnIdleAgentWithAPersonIsLeftAloneAndWithoutOneIsStoodDown(t *testing.T) {
	ctx := context.Background()
	d := agent("designer", "designer", "", "hub", 0, 0)
	d.Effective.IdleTimeout = "10m"
	idle := Observed{Held: true, State: contract.Idle, Session: "s1", IdleSince: t0.Add(-22 * time.Minute)}
	plan := func(a Agent) Action {
		t.Helper()
		p := Make(ctx, World{Project: "acme", Agents: []Agent{a}, Observed: map[string]Observed{a.Name: idle}}, guards(9), t0)
		if len(p.Actions) != 1 {
			t.Fatalf("%d actions: %s", len(p.Actions), actions(p))
		}
		return p.Actions[0]
	}

	if act := plan(d); act.Do != Sleep {
		t.Fatalf("the control, no person: %s %q", act.Do, act.Reason)
	}
	d.WithYou = "with you since 10:52Z until 11:22Z"
	if act := plan(d); act.Do != Leave || !strings.Contains(act.Reason, "with you since 10:52Z until 11:22Z") {
		t.Errorf("a focus typed 25m ago: %s %q", act.Do, act.Reason)
	}
	d.WithYou = "with you: its turns are unread (spool: permission denied)"
	if act := plan(d); act.Do != Leave || !strings.Contains(act.Reason, "its turns are unread") {
		t.Errorf("turns unread: %s %q", act.Do, act.Reason)
	}
}
