package plan

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A dispatch is the go (#128): a note held for an on-demand worker starts or
// resumes it whether or not its lead is up, and the lead, on-demand and
// asleep, stays down. A worker with no note still waits for its parent, which
// is a roster's first boot.
//
// What it costs when this fails: 160 holds of "waits for its parent to be at
// its prompt" on a night run, each an engineer idle until its lead is up.
func TestADispatchStartsTheWorkerWhetherOrNotItsLeadIsUp(t *testing.T) {
	ctx := context.Background()
	lead := agent("lead", "lead", "", "", 0, 0)
	lead.OnDemand, lead.Asleep = true, true
	for _, c := range []struct {
		name   string
		held   int
		onDemd bool
		want   string
	}{
		{"a note held", 1, true, "leave lead, resume worker"},
		{"two notes held", 2, true, "leave lead, resume worker"},
		{"no note: the first boot waits for the parent", 0, false, "leave lead, wait worker #1"},
	} {
		w := agent("worker", "builder", "", "lead", 1, 0)
		w.OnDemand, w.Held = c.onDemd, c.held
		world := World{Project: "acme", Agents: []Agent{lead, w},
			Observed: map[string]Observed{"worker": {Session: "s-1", Conversation: spec.Yes}}}
		p := Make(ctx, world, guards(9), t0)
		if got := actions(p); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		if c.held > 0 && !p.Actions[1].Dispatch {
			t.Errorf("%s: the start is not marked a dispatch: %+v", c.name, p.Actions[1])
		}
	}
}
