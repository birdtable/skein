package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
)

// up at a machine whose other fleet, tidy, keeps a floor of 2 starts only into
// the places that floor leaves, with nothing of tidy's running.
//
// What it costs when this fails: one fleet takes every place on the machine,
// and the other's agents never start.
func TestUpTakesNoPlaceInsideAnotherFleetsFloor(t *testing.T) { //nolint:paralleltest // serial: newProject sets the process's environment
	for _, c := range []struct { //nolint:paralleltest // serial: as its parent
		name, machine string
		starts        int
	}{
		{"no floor, both start", "cap = 3\n", 2},
		{"one place is outside the floor", "cap = 3\n[fleets.tidy]\nfloor = 2\n", 1},
		{"every place is inside the floor", "cap = 2\n[fleets.tidy]\nfloor = 2\n", 0},
		{"its own floor holds nothing against it", "cap = 2\n[fleets.acme]\nfloor = 2\n", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newProject(t, strings.Replace(capOneRoster, "cap = 1", "cap = 2", 1))
			p.worktree(t, "builder")
			p.worktree(t, "tester")
			machineToml(t, c.machine)
			dryRun(t, false)
			noGates(t)
			out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
			if len(p.starts()) != c.starts {
				t.Fatalf("exit %d, %d starts, want %d:\n%s", code, len(p.starts()), c.starts, out)
			}
			if flat := strings.Join(strings.Fields(out), " "); c.starts < 2 && !strings.Contains(flat, "other fleets' floors keep 2") {
				t.Errorf("the refusal does not name the floor:\n%s", out)
			}
		})
	}
}

// With no cap key, check holds the floors to the cap derived from the machine.
//
// What it costs when this fails: floors no machine could hold pass check.
func TestCheckRefusesFloorsPastTheDerivedCap(t *testing.T) { //nolint:paralleltest // serial: newProject sets the process's environment
	p := newProject(t, capOneRoster)
	machineToml(t, "[fleets.tidy]\nfloor = 1000000\n")
	out, code := capture(t, func() int { return CheckWith(t.Context(), envDirs(t), CheckOptions{File: p.file}) })
	if flat := strings.Join(strings.Fields(out), " "); code != ending.Code(ending.Failed) || !strings.Contains(flat, "the floors add up to 1000000") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// capOneRoster is acme with a cap of one and two builders.
const capOneRoster = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 1

[[agent]]
name     = "builder"
role     = "builder"
repo     = "me/acme"
worktree = "builder"

[[agent]]
name     = "tester"
role     = "builder"
repo     = "me/acme"
worktree = "tester"
`
