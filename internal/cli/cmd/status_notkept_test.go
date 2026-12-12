package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// status says, on a line of its own, a fleet whose agents run while the
// Engine does not keep it, naming the line that hands it over; a fleet it
// keeps, or one with no agent running, has the channel's line as before.
//
// What it costs when this fails: a fleet runs with no rounds, and nothing
// tells the operator.
func TestStatusSaysAFleetTheEngineDoesNotKeepWhileItsAgentsRun(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor
	p := newProject(t, parkRoster)
	f, code := load(envDirs(t), p.file)
	if f == nil {
		t.Fatalf("load: exit %d", code)
	}
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return &fakeDoor{upAt: 1} })
	sr := statusRead{dirs: envDirs(t)}
	r := &StatusReport{Agents: []AgentStatus{{Name: "builder", PID: 4242}}}
	line := sr.keptChannel(f.Project, len(f.Agents)+len(f.Kinds), f.Notify.TellsNoPerson(), r)
	if got := line(false); !strings.Contains(got, "the Engine does not keep acme for rounds, and its agents run") || !strings.Contains(got, "up --apply hands it over") {
		t.Errorf("not kept, an agent running: %q", got)
	}
	if got := line(true); strings.Contains(got, "does not keep") {
		t.Errorf("kept: %q", got)
	}
	r.Agents[0].PID = 0
	if got := line(false); strings.Contains(got, "does not keep") {
		t.Errorf("not kept, no agent running: %q", got)
	}
}

// skein engine says each fleet whose worker runs on call alone, the Engine
// keeping it for no rounds, and nothing of a fleet it keeps.
//
// What it costs when this fails: the Engine block lists a fleet on call
// beside the fleets it keeps, and reads as keeping it.
func TestTheEngineBlockSaysAFleetOnCallAlone(t *testing.T) { //nolint:paralleltest // serial: it swaps con's output
	d := envDirs(t)
	got := engine.Looked{Fleets: []engine.FleetLook{{Name: "acme"}, {Name: "tidy"}}}
	if _, err := memoryList(d.State).Hand(context.Background(), spec.Fleet{Name: "tidy", File: "/box/tidy/skein.toml"}); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return onCallLines(context.Background(), d, got) })
	if code != 0 || !strings.Contains(out, "does not keep acme for rounds, and its worker is on call alone") || strings.Contains(out, "keep tidy") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}
