package watch

import (
	"context"
	"strings"
	"testing"
	"time"

	nfake "github.com/birdtable/skein/internal/adapters/notify/fake"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// refused is the gate's refusal of agent's push at at, under hold id.
func refused(agent, id string, at time.Time) spec.SpoolEvent {
	return spec.SpoolEvent{TS: at, Agent: agent, Kind: spec.SpoolGuardDecision, Data: map[string]any{"guard": "gate", "decision": "deny", spec.KeyHold: id}}
}

// An agent whose last push a hold refused is told once the hold leaves
// the phase file, and only that agent, dated by the refusal, so a second
// round tells it nothing more; an agent a hold in force refused last is
// still held, whatever lifted before; a refusal under no hold is no
// hold's; and the line says to push again, with no person routed it.
//
// What it costs when this fails: a frozen agent sits on finished work after
// the freeze lifts, or is told the hold lifted while another still holds it,
// or the operator is pushed for every lift.
func TestAnAgentAHoldRefusedIsToldOnceItLifts(t *testing.T) {
	t.Parallel()
	events := []spec.SpoolEvent{
		refused("builder-2", "h1", t0),
		refused("builder-2", "h1", t0.Add(5*time.Minute)),
		refused("web-builder", "h1", t0),
		refused("web-builder", "h2", t0.Add(time.Minute)),
		{TS: t0, Agent: "shop-lead", Kind: spec.SpoolGuardDecision, Data: map[string]any{"guard": "gate", "decision": "deny"}},
	}
	if !AnyHoldRefused(events) || AnyHoldRefused(events[4:]) {
		t.Error("whether a hold refused")
	}
	if got := HoldsLifted(events, []string{"h1", "h2"}); len(got) != 0 {
		t.Errorf("every hold in force: %+v", got)
	}
	got := HoldsLifted(events, []string{"h2"})
	if len(got) != 1 || got[0].Agent != "builder-2" || !got[0].Since.Equal(t0.Add(5*time.Minute)) || got[0].Lead != "" || got[0].Operator ||
		len(got[0].told()) != 1 || got[0].told()[0] != "builder-2" {
		t.Fatalf("h1 lifted: %+v", got)
	}

	now := t0.Add(40 * time.Minute)
	push := &nfake.Fake{}
	var to []string
	var notes []spec.InboxNote
	d := Deps{Notices: rows(), Notify: pushAsks(), Dirs: paths.Dirs{State: isolate.TempDir(t)}, Now: func() time.Time { return now }, Notifier: push,
		Post: func(_ paths.Dirs, _, agent string, n spec.InboxNote) error {
			to, notes = append(to, agent), append(notes, n)
			return nil
		}}
	for range 2 {
		if _, err := Round(context.Background(), "acme", got, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(notes) != 1 || to[0] != "builder-2" || len(push.Sent) != 0 {
		t.Fatalf("told %v %+v, pushed %d; want builder-2 told once and no person", to, notes, len(push.Sent))
	}
	if want := "builder-2 hold lifted: hold h1, which refused your push, is out of the phase file. Push again"; !strings.HasPrefix(notes[0].Text, want) {
		t.Errorf("note %q, want it to start %q", notes[0].Text, want)
	}
}
