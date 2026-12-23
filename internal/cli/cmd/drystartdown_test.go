package cmd

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// downHolds is a stopped Engine's holds: they are in its database, and it
// does not answer.
type downHolds struct{ spec.HoldRows }

func (downHolds) Holds(context.Context, string) ([]spec.StopHold, error) {
	return nil, spec.ErrEngineDown
}

// downList is a stopped Engine's list of fleets, in its database too.
type downList struct{ spec.FleetList }

func (downList) Read(context.Context) ([]spec.Fleet, error) { return nil, spec.ErrEngineDown }

// A person's dry start of the fleet, or of one agent, with the Engine
// stopped says the start would start the Engine, and that each agent's own
// start is checked once it answers: it ends done and starts nothing. An
// agent's, whose start never starts the Engine, still fails, saying what
// could not be read.
//
// What it costs when this fails: whoever asks what a start would do, on a
// machine whose Engine rests, is told that nothing can be planned, though the
// start itself would work.
func TestADryStartWithTheEngineDownSaysItWouldStartIt(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, launchdHere, the holds, Engine and con.DryRun()
	swap(t, &launchdHere, true) // the unit is the fake's, whatever system this is
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	restore := spec.RegisterHolds(func(string) spec.HoldRows { return downHolds{} })
	t.Cleanup(restore)
	swap(t, &Engine, spec.Engine{List: func(string) spec.FleetList { return downList{} }})
	unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
	engineHere(t, &fakeDoor{}, unit)
	dryRun(t, true)
	fleet := func() int { return Plan(envDirs(t), PlanOptions{File: p.file}) }
	for _, c := range []struct {
		name string
		run  func() int
	}{
		{"fleet start", fleet},
		{"agent start", func() int { return Start(StartOptions{File: p.file, Name: "builder"}) }},
	} {
		out, code := capture(t, c.run)
		flat := strings.Join(strings.Fields(out), " ")
		if code != 0 || unit.starts != 0 {
			t.Errorf("%s: exit %d with %d starts of the Engine, want 0 and none:\n%s", c.name, code, unit.starts, out)
		}
		says(t, c.name, flat, "would start dev.skein.engine the Engine, which does not answer on its socket", "checked once the Engine answers")
		if strings.Contains(flat, "nothing can be planned") || strings.Contains(flat, "would start builder") {
			t.Errorf("%s: want builder's start neither failed nor promised:\n%s", c.name, out)
		}
	}
	t.Setenv("SKEIN_AGENT", "hub")
	out, code := capture(t, fleet)
	if flat := strings.Join(strings.Fields(out), " "); code == 0 || strings.Contains(flat, "would start dev.skein.engine") || !strings.Contains(flat, spec.ErrEngineDown.Error()) {
		t.Errorf("an agent's: exit %d, want it failed, naming what was not read:\n%s", code, out)
	}
}
