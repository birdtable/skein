package observe

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/launcher/fake"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// What it costs when this fails: a machine that cannot be reached drops
// out of the set, and its agents read as absent or idle while they work
// there, so one is started a second time or stood down mid-turn (R5).
func TestObserveMachines(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	held := func(project, agent string) *fake.Launcher {
		l := fake.New()
		if _, err := l.Start(ctx, project, agent, spec.Command{}); err != nil {
			t.Fatal(err)
		}
		return l
	}
	box, far, down := held("acme", "hub"), held("acme", "builder-2"), held("acme", "builder-3")
	down.Fail["listall"] = errors.New("ssh: connect to host far: timed out")
	agents := []MachineAgent{{"box", "hub"}, {"far", "builder-2"}, {"down", "builder-3"}, {"bare", "builder-4"}}

	got := Machines(ctx, []MachineLauncher{{"far", far}, {"box", box}, {"down", down}, {"bare", nil}}, agents)

	// Two machines' sessions are in one set, by machine.
	if len(got.Sessions) != 2 || got.Sessions[0].Machine != "box" || got.Sessions[1].Machine != "far" {
		t.Errorf("sessions %+v, want one of box's and one of far's, in machine order", got.Sessions)
	}
	// An unreachable machine's agents are unknown, saying why, and the
	// reachable machines' are not.
	for agent, want := range map[string]string{"builder-3": "timed out", "builder-4": "cannot list"} {
		if why := got.Unknown[agent]; !strings.Contains(why, want) {
			t.Errorf("%s: %q, want unknown saying %q", agent, why, want)
		}
	}
	if len(got.Unknown) != 2 || len(got.Unread) != 2 {
		t.Errorf("unknown %v, unread %v: want the two machines that did not answer, and only theirs", got.Unknown, got.Unread)
	}
}
