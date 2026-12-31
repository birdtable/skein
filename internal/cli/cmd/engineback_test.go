package cmd

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein engine stop --back-to has skein-database set the databases back once
// the Engine has ended, or where none runs, and says what comes next. What it
// can't do it says before anything stops, and a database not set back fails
// it, naming the database. It starts no Engine.
//
// What it costs when this fails: a person who goes back to the older release
// is told it is safe while its Engine refuses their databases, or has their
// Engine stopped for a way back that was never there.
func TestAStopOnTheWayBackSetsTheDatabasesBack(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Database and con.DryRun()
	unitHere(t)
	d := envDirs(t)
	d.State = isolate.TempDir(t)
	bin := isolate.TempDir(t)
	swap(t, &EngineBeside, func(string) string { return filepath.Join(bin, "skein-engine") })
	const to = "v0.7.0"
	for _, c := range []struct {
		what, back         string
		down, dry, missing bool
		broken             []spec.BrokenDatabase
		fails              error
		steps              int
		up                 bool // the Engine is left running
		code               string
		say                []string
	}{
		{what: "the Engine up", back: to, steps: 1, say: []string{"2 databases back to v0.7.0's layout", "engine start"}},
		{what: "the Engine down", back: to, down: true, steps: 1, say: []string{"2 databases back to v0.7.0's layout", "engine start"}},
		{what: "a dry run", back: to, dry: true, up: true, say: []string{"2 databases back to v0.7.0's layout"}},
		{what: "a dry run, the Engine down", back: to, down: true, dry: true, say: []string{"2 databases back to v0.7.0's layout", "nothing was set back"}},
		{what: "a release not known", back: "v0.1.0", up: true, code: ending.Usage, say: []string{"nothing was stopped", "v0.1.0", to}},
		{what: "no skein-database", back: to, missing: true, up: true, code: ending.Failed, say: []string{"nothing was stopped", "is missing"}},
		{
			what: "one that does not open", back: to, broken: []spec.BrokenDatabase{{Name: "fleet-acme", Reason: "torn"}}, steps: 1, code: ending.Failed,
			say: []string{"fleet-acme: torn", "--back-to v0.7.0 tries again"},
		},
		{what: "one not set back", back: to, fails: errors.New("fleet-acme was not set back: no room"), steps: 1, code: ending.Failed, say: []string{"the Engine is stopped", "no room", "tries again"}},
	} {
		door := stopDoor()
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		if c.down {
			door.upAt = 0
		}
		engineHere(t, door, unit)
		dryRun(t, c.dry)
		swap(t, &Runnable, func(string) bool { return !c.missing })
		steps := 0
		swap(t, &Database, DatabaseProgram{
			OnDisk: func(paths.Dirs) ([]string, error) { return []string{"fleet-acme", spec.MachineDatabaseName}, nil },
			Step: func(_ context.Context, _, program string, names []string, back string) ([]spec.BrokenDatabase, error) {
				if door.upAt != 0 {
					t.Errorf("%s: set back while the Engine runs", c.what)
				}
				if back != to || filepath.Dir(program) != bin || !slices.Equal(names, []string{"fleet-acme", spec.MachineDatabaseName}) {
					t.Errorf("%s: %s sets %q back to %q", c.what, program, names, back)
				}
				steps++
				return c.broken, c.fails
			},
		})
		out, code := capture(t, func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{BackTo: c.back}) })
		if steps != c.steps || unit.starts != 0 || (door.upAt != 0) != c.up {
			t.Errorf("%s: %d steps, %d starts, the Engine up %t, want %d, none and %t:\n%s", c.what, steps, unit.starts, door.upAt != 0, c.steps, c.up, out)
		}
		if want := ending.Code(cmp.Or(c.code, ending.Done)); code != want {
			t.Errorf("%s: exit %d, want %d:\n%s", c.what, code, want, out)
		}
		for _, want := range c.say {
			if !strings.Contains(strings.Join(strings.Fields(out), " "), want) {
				t.Errorf("%s: it does not say %q:\n%s", c.what, want, out)
			}
		}
	}
}
