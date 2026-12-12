package watch

import (
	"context"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// clearDenied is a refused skein clear's guard.decision line, as the
// command writes it, by agent at at.
func clearDenied(agent string, at time.Time, why string) spec.SpoolEvent {
	return spec.SpoolEvent{TS: at, Agent: agent, Kind: spec.SpoolGuardDecision,
		Data: map[string]any{"guard": spec.GuardClearName, "decision": spec.DecisionDeny, "reason": why}}
}

// A refused skein clear is told to the agent's lead once, with each path
// and why, and never to a person, though a route of [notify] pushes every
// info to one; an agent the operator leads makes no finding, and another
// guard's deny, or another agent's refusal, is not this agent's.
//
// What it costs when this fails: an agent that keeps naming a path outside
// its folders is never steered by its lead, the lead is told the same
// refusal every round, or the operator is woken for an agent's cleanup.
func TestARefusedClearIsToldOnceToTheLeadAndNeverAPerson(t *testing.T) {
	t.Parallel()
	now := t0.Add(5 * time.Minute)
	events := []spec.SpoolEvent{
		clearDenied("builder-2", t0, "/: not a path inside a folder: name a path inside it"),
		clearDenied("builder-3", t0, "~: outside the agent's scratch and worktree: ask your lead with skein send"),
		{TS: t0, Agent: "builder-2", Kind: spec.SpoolGuardDecision, Data: map[string]any{"guard": "gate", "decision": spec.DecisionDeny}},
	}
	builder := Agent{Name: "builder-2", Parent: "shop-lead"}
	found := clearFindings(builder, events)
	if len(found) != 1 || found[0].Lead != "shop-lead" ||
		found[0].Line(now) != "builder-2 was refused a removal: /: not a path inside a folder: name a path inside it" {
		t.Fatalf("the findings: %+v", found)
	}
	if hub := clearFindings(Agent{Name: "builder-2", Parent: formation.Operator}, events); len(hub) != 0 {
		t.Errorf("an agent the operator leads: %+v, want no finding", hub)
	}

	routes := &formation.Notify{Routes: []formation.NotifyRoute{
		{Kinds: []string{formation.NoticeInfo}, To: formation.ToOperator, Channels: []string{formation.ChannelPush}},
	}}
	push := &nfake.Fake{}
	var to []string
	d := Deps{Notices: rows(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now }, Notifier: push, Notify: routes,
		Post: func(_ paths.Dirs, _, agent string, n spec.InboxNote) error {
			if !strings.Contains(n.Text, "refused a removal") {
				t.Errorf("posted %q", n.Text)
			}
			to = append(to, agent)
			return nil
		}}
	for round := range 3 {
		if _, err := Round(context.Background(), "acme", found, d); err != nil {
			t.Fatalf("round %d: %v", round+1, err)
		}
	}
	if len(to) != 1 || to[0] != "shop-lead" || len(push.Sent) != 0 {
		t.Fatalf("posted to %v and pushed %d over three rounds; want the lead told once and no push", to, len(push.Sent))
	}
}
