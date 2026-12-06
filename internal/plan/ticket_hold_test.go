package plan

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
)

// An engineer idle past its idle_timeout is not stood down while
// it holds an open ticket, or while the lead it reports to is working. A
// ticket that cannot be read holds it too. A merged ticket and an
// idle lead leave the rule as it was.
//
// What it costs when this fails: an engineer waiting on its lead's answer is
// pushed through the repo's gates and its seat is thrown away, and the lead's
// next note wakes it for work the lead had the whole time.
func idleEngineer(t *testing.T, o func(*Observed), lead Observed) Action {
	t.Helper()
	hub := agent("hub", "lead", "", "", 0, 0)
	ld := agent("lead", "lead", "", "hub", 1, 0)
	b2 := agent("builder-2", "builder", "", "lead", 2, 0)
	b2.Effective.IdleTimeout = "10m"
	idle := Observed{Held: true, State: contract.Idle, Session: "s2", IdleSince: t0.Add(-12 * time.Minute)}
	if o != nil {
		o(&idle)
	}
	w := World{Project: "acme", Agents: []Agent{hub, ld, b2}, Observed: map[string]Observed{
		"hub": {Held: true, State: contract.Working, Session: "s0"}, "lead": lead, "builder-2": idle}}
	p := Make(context.Background(), w, guards(9), t0)
	for _, a := range p.Actions {
		if a.Agent == "builder-2" {
			return a
		}
	}
	t.Fatalf("no action for builder-2: %s", actions(p))
	return Action{}
}

func TestAnEngineerHoldingAnOpenTicketIsNotStoodDown(t *testing.T) {
	leadIdle := Observed{Held: true, State: contract.Idle, Session: "s1", IdleSince: t0.Add(-time.Minute)}

	act := idleEngineer(t, func(o *Observed) { o.Ticket = "acme/shop#14" }, leadIdle)
	if act.Do != Leave || !strings.Contains(act.Reason, "kept up: it holds acme/shop#14") {
		t.Errorf("an open ticket: %s %q", act.Do, act.Reason)
	}

	// the control: its ticket merged, so the ledger line holds nothing open
	act = idleEngineer(t, nil, leadIdle)
	if act.Do != Sleep || !strings.Contains(act.Reason, "idle 12m0s, past its idle_timeout of 10m: asks it to stand down, and holds it asleep") {
		t.Errorf("a merged ticket: %s %q", act.Do, act.Reason)
	}
}

func TestAnEngineerWhoseLeadIsWorkingIsNotStoodDown(t *testing.T) {
	working := Observed{Held: true, State: contract.Working, Session: "s1"}
	idle := Observed{Held: true, State: contract.Idle, Session: "s1", IdleSince: t0.Add(-time.Minute)}

	act := idleEngineer(t, nil, working)
	if act.Do != Leave || !strings.Contains(act.Reason, "kept up: lead, which it reports to, is working") {
		t.Errorf("lead working: %s %q", act.Do, act.Reason)
	}
	if act := idleEngineer(t, nil, idle); act.Do != Sleep {
		t.Errorf("lead idle: %s %q", act.Do, act.Reason)
	}
}

func TestAnEngineerWhoseTicketIsUnreadIsNotStoodDown(t *testing.T) {
	idle := Observed{Held: true, State: contract.Idle, Session: "s1", IdleSince: t0.Add(-time.Minute)}
	act := idleEngineer(t, func(o *Observed) { o.TicketUnread = "the index: not opened" }, idle)
	if act.Do != Leave || !strings.Contains(act.Reason, "its ticket is unread") || !strings.Contains(act.Reason, "the index: not opened") {
		t.Errorf("ticket unread: %s %q", act.Do, act.Reason)
	}
}
