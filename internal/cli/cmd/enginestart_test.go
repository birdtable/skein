package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// waitDoor is fakeDoor that keeps the last deadline Await was given, and
// stays down past the first downFor of them, or past every one.
type waitDoor struct {
	*fakeDoor
	by      time.Time
	downFor int
	never   bool
}

func (w *waitDoor) Await(ctx context.Context, by time.Time) error {
	w.by = by
	w.downFor--
	if w.never || w.downFor >= 0 {
		return spec.ErrEngineDown
	}
	return w.fakeDoor.Await(ctx, by)
}

// engine start has the service manager start a stopped Engine, waits for
// its socket past the pause the unit may sit out, saying so, and lists what
// it resumed; past the wait it says the unit may still start it, or, where
// the unit won't, that the Engine is down. A dry run starts nothing (R1),
// and an agent is refused.
//
// What it costs when this fails: a person reads an Engine that is about to
// come up as broken, and goes back a release for nothing.
func TestEngineStart(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, loginServiceHere and con.DryRun()
	p := newProject(t, asleepRoster)
	d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}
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
		door, unit := &waitDoor{fakeDoor: &fakeDoor{}, downFor: 1}, stopped()
		before := time.Now()
		out, code := run(t, door, unit, false, "")
		if code != 0 || unit.starts != 1 {
			t.Fatalf("exit %d, %d starts:\n%s", code, unit.starts, out)
		}
		if least := spec.ServicePause + spec.EngineStartWait; door.by.Before(before.Add(least)) {
			t.Errorf("waited until %s, before the %s the unit's pause and the start take", door.by, least)
		}
		says(t, "the start", out, "waiting for dev.skein.engine to run the Engine, until "+door.by.Format(time.TimeOnly), "can pause up to 1m0s", "acme: no agent runs", "the Engine is up")
	})
	t.Run("at once", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		if out, _ := run(t, &waitDoor{fakeDoor: &fakeDoor{}}, stopped(), false, ""); strings.Contains(out, "waiting for") {
			t.Errorf("an Engine up at once was said to be waited for:\n%s", out)
		}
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
		says(t, "the dry run", out, "would start", "would resume acme: no agent runs", "nothing started")
	})
	t.Run("no answer", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		door, unit := &waitDoor{fakeDoor: &fakeDoor{}, never: true}, stopped()
		out, code := run(t, door, unit, false, "")
		if ending.KindOf(code) != ending.NotReady || strings.Contains(out, "resumed") {
			t.Errorf("an Engine its unit may still start: exit %d:\n%s", code, out)
		}
		says(t, "the limit", out, "did not answer within 1m30s", "may start it yet", "skein engine status")
		if e := ui.Ended.Load(); e == nil || e.Reason() != reasons.CauseEngineRestarting {
			t.Errorf("the ending is %+v, want the reason %s: nothing needs starting", e, reasons.CauseEngineRestarting)
		}
	})
	t.Run("the machine's restart", func(t *testing.T) { //nolint:paralleltest // serial: as its test
		file := filepath.Join(d.Config, "machine.toml")
		if err := os.WriteFile(file, []byte("[engine]\nrestart = \"off\"\nrestart_pause = \"5m\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(file) })
		door := &waitDoor{fakeDoor: &fakeDoor{}, never: true}
		out, code := run(t, door, stopped(), false, "")
		if code != ending.Code(ending.Failed) || strings.Contains(out, "may start it yet") {
			t.Errorf("a dead unit that is not started again: exit %d:\n%s", code, out)
		}
		says(t, "the machine's pause", out, "did not answer within 5m30s")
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
