package cmd

import (
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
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
