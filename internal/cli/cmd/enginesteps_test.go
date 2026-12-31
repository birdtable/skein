package cmd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A restart, and a start of a stopped Engine, onto another release has
// skein-database step the databases once the old Engine has ended and before
// the new one starts; a step not made starts no Engine and names the
// database, and one that does not open for another reason holds nothing. A
// restart of the same release, a dry run and a machine with no database step
// nothing.
//
// What it costs when this fails: an upgrade whose step fails starts an Engine
// that can't open its databases, and every agent's tool call is refused, or
// two programs hold one database file at once.
func TestTheDatabasesAreSteppedBeforeAnotherReleasesEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Database and con.DryRun()
	unitHere(t)
	d := envDirs(t)
	d.State = isolate.TempDir(t)
	bin := isolate.TempDir(t)
	swap(t, &EngineBeside, func(string) string { return filepath.Join(bin, "skein-engine") })
	here := "skein-engine " + thisBuild.String()
	for _, c := range []struct {
		what            string
		last            string // the build of the Engine before
		down, dry, none bool
		missing         bool
		broken          []spec.BrokenDatabase
		fails           error
		steps, starts   int
		code            string
		say             []string
	}{
		{what: "onto another release", last: "skein-engine v0.0.1", steps: 1, starts: 1, say: []string{"2 databases to this release's layout"}},
		{what: "a start onto another release", last: "skein-engine v0.0.1", down: true, steps: 1, starts: 1, say: []string{"2 databases to this release's layout"}},
		{what: "the build before not read", steps: 1, starts: 1},
		{what: "the same release", last: here, starts: 1},
		{what: "no database", last: "skein-engine v0.0.1", none: true, starts: 1},
		{what: "a dry run", last: "skein-engine v0.0.1", dry: true, say: []string{"2 databases to this release's layout"}},
		{what: "no skein-database", last: "skein-engine v0.0.1", missing: true, starts: 1, say: []string{"is missing"}},
		{what: "one that does not open", last: "skein-engine v0.0.1", broken: []spec.BrokenDatabase{{Name: "fleet-acme", Reason: "torn"}}, steps: 1, starts: 1, say: []string{"fleet-acme does not open: torn"}},
		{
			what: "a step not made", last: "skein-engine v0.0.1", fails: fmt.Errorf("fleet-acme: %w", spec.ErrNotStepped), steps: 1, code: ending.Failed,
			say: []string{"the Engine was not started", "fleet-acme", "engine start tries again"},
		},
		{what: "no answer", last: "skein-engine v0.0.1", fails: errors.New("gave no answer"), steps: 1, code: ending.Failed, say: []string{"the Engine was not started", "gave no answer"}},
	} {
		door := stopDoor()
		unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
		if c.down {
			door.upAt = 0
		}
		engineHere(t, door, unit)
		dryRun(t, c.dry)
		swap(t, &EngineTraces, func(string) spec.EngineTraces { return &builds{of: []string{c.last}} })
		swap(t, &Runnable, func(string) bool { return !c.missing })
		var stepped [][]string
		swap(t, &Database, DatabaseProgram{
			OnDisk: func(paths.Dirs) ([]string, error) {
				if c.none {
					return nil, nil
				}
				return []string{"fleet-acme", spec.MachineDatabaseName}, nil
			},
			Step: func(_ context.Context, _, program string, names []string, back string) ([]spec.BrokenDatabase, error) {
				if door.upAt != 0 || unit.starts != 0 {
					t.Errorf("%s: stepped while an Engine runs", c.what)
				}
				if filepath.Dir(program) != bin {
					t.Errorf("%s: stepped by %s, want the one beside the Engine", c.what, program)
				}
				if back != "" {
					t.Errorf("%s: set back to %q", c.what, back)
				}
				stepped = append(stepped, slices.Clone(names))
				return c.broken, c.fails
			},
		})
		out, code := capture(t, func() int { return engineStop(t.Context(), d, "", true, EngineStopOptions{}) })
		if len(stepped) != c.steps || unit.starts != c.starts {
			t.Errorf("%s: %d steps and %d starts, want %d and %d:\n%s", c.what, len(stepped), unit.starts, c.steps, c.starts, out)
		}
		if want := ending.Code(cmp.Or(c.code, ending.Done)); code != want {
			t.Errorf("%s: exit %d, want %d:\n%s", c.what, code, want, out)
		}
		for _, want := range c.say {
			if !strings.Contains(out, want) {
				t.Errorf("%s: it does not say %q:\n%s", c.what, want, out)
			}
		}
	}
}
