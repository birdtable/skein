package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// waitDoor is fakeDoor that keeps the deadline Await was given, and can
// stay down past it.
type waitDoor struct {
	*fakeDoor
	by    time.Time
	never bool
}

func (w *waitDoor) Await(ctx context.Context, by time.Time) error {
	w.by = by
	if w.never {
		return spec.ErrEngineDown
	}
	return w.fakeDoor.Await(ctx, by)
}

// engine start has the service manager start a stopped Engine, waits for
// its socket up to the contract's limit and lists what it resumed; a dry
// run starts nothing (R1), and an agent is refused.
func TestEngineStart(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, loginServiceHere and con.DryRun()
	p := newProject(t, asleepRoster)
	d := paths.Dirs{State: isolate.TempDir(t)}
	list := &memoryFleets{have: []spec.Fleet{{Name: "acme", File: p.file}}}
	swap(t, &Engine.List, func(string) spec.FleetList { return list })
	swap(t, &loginServiceHere, true)
	run := func(t *testing.T, door *waitDoor, unit *fakeEngineUnit, dry bool, who string) (string, int) {
		t.Helper()
		engineHere(t, door.fakeDoor, unit)
		swap(t, &EngineDoor, func(string) spec.EngineDoor { return door })
		dryRun(t, dry)
		return capture(t, func() int { return engineStart(t.Context(), d, who) })
	}
	stopped := func() *fakeEngineUnit {
		return &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
	}
	t.Run("start", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		door, unit := &waitDoor{fakeDoor: &fakeDoor{}}, stopped()
		before := time.Now()
		out, code := run(t, door, unit, false, "")
		if code != 0 || unit.starts != 1 {
			t.Fatalf("exit %d, %d starts:\n%s", code, unit.starts, out)
		}
		if door.by.Before(before.Add(spec.EngineStartWait)) {
			t.Errorf("waited until %s, before the %s the start is given", door.by, spec.EngineStartWait)
		}
		says(t, "the start", out, "dev.skein.engine", "resumed acme  hub", "the Engine is up")
	})
	t.Run("three fleets", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		swap(t, &list.have, append(list.have[:1:1], spec.Fleet{Name: "ops", File: p.file}, spec.Fleet{Name: "tidy", File: p.file}))
		out, _ := run(t, &waitDoor{fakeDoor: &fakeDoor{}}, stopped(), false, "")
		says(t, "the end", out, "the Engine is up: 3 fleets resumed")
	})
	t.Run("dry run", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		door, unit := &waitDoor{fakeDoor: &fakeDoor{}}, stopped()
		out, _ := run(t, door, unit, true, "")
		if unit.starts != 0 || !door.by.IsZero() {
			t.Errorf("a dry run: %d starts, waited %v", unit.starts, door.by)
		}
		says(t, "the dry run", out, "would start", "would resume acme", "nothing started")
	})
	t.Run("no answer", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		door, unit := &waitDoor{fakeDoor: &fakeDoor{}, never: true}, stopped()
		out, code := run(t, door, unit, false, "")
		if code != ending.Code(ending.Failed) || strings.Contains(out, "resumed") {
			t.Errorf("an Engine that never answers: exit %d:\n%s", code, out)
		}
		says(t, "the limit", out, "did not answer within 30s")
	})
	t.Run("agent", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		for _, dry := range []bool{true, false} {
			door, unit := &waitDoor{fakeDoor: &fakeDoor{}}, stopped()
			out, code := run(t, door, unit, dry, "builder-1")
			if code != ending.Code(ending.Refused) || unit.starts != 0 || door.ups != 0 {
				t.Errorf("an agent, dry %v: exit %d, %d starts, %d asks:\n%s", dry, code, unit.starts, door.ups, out)
			}
		}
	})
}

// memoryFleets is the Engine's list as a test sets it, only read.
type memoryFleets struct {
	spec.FleetList
	have []spec.Fleet
}

func (m *memoryFleets) Read(context.Context) ([]spec.Fleet, error) { return m.have, nil }
