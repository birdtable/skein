package cmd

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// setup says, where a login service runs the Engine, that the Engine starts
// at a login and not at boot with nobody logged in, and the step that turns
// that on, which is a person's and never skein's (R6): in its dry run and
// its real one. Where no login service runs, it says nothing of it.
//
// What it costs when this fails: a machine nobody logs into reboots, and
// every fleet on it stays down until someone logs in, with nothing having
// said so at setup.
func TestSetupSaysTheStartAtBootStep(t *testing.T) { //nolint:paralleltest // serial: it swaps loginServiceHere, skeinPath and con.DryRun()
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	onlyTheFake(t)
	bin := aBinary(t)
	runsAs(t, bin)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" })
	step := loginItemLine()
	for _, c := range []struct {
		name         string
		service, dry bool
	}{{"dry run", true, true}, {"apply", true, false}, {"no login service", false, false}} {
		swap(t, &loginServiceHere, c.service)
		dryRun(t, c.dry)
		out, _ := capture(t, func() int { return Setup(t.Context(), SetupOptions{File: p.file}) })
		if said := strings.Contains(strings.Join(strings.Fields(out), " "), step); said != c.service {
			t.Errorf("%s: setup says the start-at-boot step %v, want %v:\n%s", c.name, said, c.service, out)
		}
	}
}

// An account for which no login service runs, as in a container, is not told
// how to start at boot: no unit is written there, so the step would do nothing.
func TestTheStartAtBootStepIsNotForAnAccountWithNoLoginService(t *testing.T) { //nolint:paralleltest // serial: it swaps loginServiceHere and launchd
	serviceHere(t)
	d := paths.Dirs{State: isolate.TempDir(t)}
	for name, c := range map[string]struct {
		state error
		says  bool
	}{
		"none runs":  {fmt.Errorf("%w: no bus", spec.ErrNoLoginService), false},
		"one runs":   {nil, true},
		"can't tell": {errors.New("its socket is there"), true},
	} {
		swap(t, &launchd, func() spec.Service { return &fakeEngineUnit{stateErr: c.state} })
		out, _ := capture(t, func() int { moveEngine(t.Context(), d, "acme"); return 0 })
		if said := strings.Contains(strings.Join(strings.Fields(out), " "), loginItemLine()); said != c.says {
			t.Errorf("%s: the start-at-boot step is said %v, want %v:\n%s", name, said, c.says, out)
		}
	}
}
