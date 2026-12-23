package root

import (
	"context"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// away wires an Engine that does not answer, restarting or only down, and is
// how often it was waited for.
func away(t *testing.T, restarting bool) (waits *int) {
	t.Helper()
	wasDirs, wasDoor, wasTraces := cmd.ReadDirs, cmd.EngineDoor, cmd.EngineTraces
	t.Cleanup(func() { cmd.ReadDirs, cmd.EngineDoor, cmd.EngineTraces = wasDirs, wasDoor, wasTraces })
	d := paths.Dirs{State: isolate.TempDir(t)}
	projectfake.Wire(t, d.State).Down = spec.ErrEngineDown
	e := awayEngine{restarting: restarting, waits: new(int)}
	cmd.ReadDirs = func() (paths.Dirs, error) { return d, nil }
	cmd.EngineDoor = func(string) spec.EngineDoor { return e }
	cmd.EngineTraces = func(string) spec.EngineTraces { return e }
	return e.waits
}

type awayEngine struct {
	spec.EngineDoor
	spec.EngineTraces
	restarting bool
	waits      *int
}

func (e awayEngine) Restarting(time.Time) bool { return e.restarting }

func (e awayEngine) Await(context.Context, time.Time) error { *e.waits++; return spec.ErrEngineDown }

// commandsOf is every command under c that runs, and not only holds others.
func commandsOf(c *cobra.Command) []*cobra.Command {
	var out []*cobra.Command
	for _, sub := range c.Commands() {
		if sub.Runnable() {
			out = append(out, sub)
		}
		out = append(out, commandsOf(sub)...)
	}
	return out
}

// Where the registry can't be read and SKEIN_FLEET, or SKEIN_PROJECT with none, names a fleet that is
// not the folder's, a command stops, naming the fleet it did not look up, and
// never runs on the folder's skein.toml. It runs where the folder's own file
// is that fleet's, or --file names one, and so does a command that takes no
// roster: the Engine's start among them.
//
// What it costs when this fails: with the Engine down, an agent of one fleet
// that stands in another's folder starts, stops or edits the other's agents.
//
// Serial: it swaps the Engine's wiring and the environment.
func TestAnUnreadRegistryStopsACommandAndNeverFallsToTheFolder(t *testing.T) {
	away(t, false)
	t.Setenv("SKEIN_FILE", "")
	t.Setenv("SKEIN_AGENT", "builder")
	t.Chdir(fixtures.Project("tidy"))
	for _, c := range []struct {
		name, project string
		fleet         string // SKEIN_FLEET
		args          []string
		ran           bool
	}{
		{name: "a read", project: "acme", args: []string{names.Plan}},
		{name: "a start", project: "acme", args: []string{names.Start, "builder"}},
		{name: "--project", args: []string{names.Plan, "--project", "acme"}},
		{name: "--fleet", args: []string{names.Plan, "--fleet", "acme"}},
		{name: "SKEIN_FLEET over the folder's SKEIN_PROJECT", project: "tidy", fleet: "acme", args: []string{names.Plan}},
		{name: "the folder's own by SKEIN_FLEET", project: "acme", fleet: "tidy", args: []string{names.Plan}, ran: true},
		{name: "the folder's own fleet", project: "tidy", args: []string{names.Plan}, ran: true},
		{name: "no fleet named", args: []string{names.Plan}, ran: true},
		{name: "--file", project: "acme", args: []string{names.Plan, "--file", "skein.toml"}, ran: true},
		{name: "the Engine's start", project: "acme", args: []string{names.Engine, names.Start}, ran: true},
		{name: "a job", project: "acme", args: []string{names.Job, "tests", "--", "true"}, ran: true},
		{name: "the machine's restore", project: "acme", args: []string{names.Restore, "--machine"}, ran: true},
		{name: "a fleet's restore", project: "acme", args: []string{names.Restore}},
		{name: "the data's health", project: "acme", args: []string{names.Data}, ran: true},
		{name: "data's restore of the machine's", project: "acme", args: []string{names.Data, names.Restore, "--machine"}, ran: true},
		{name: "data's restore of a fleet's", project: "acme", args: []string{names.Data, names.Restore}},
		{name: "data's export of this folder's fleet", project: "acme", args: []string{names.Data, names.Export}},
		{name: "a tier's proof", project: "acme", args: []string{names.Proven, "--tier", "stop", "abc"}, ran: true},
	} {
		t.Setenv("SKEIN_PROJECT", c.project)
		t.Setenv("SKEIN_FLEET", c.fleet)
		r := newRoot("", "")
		one, _, err := r.Find(c.args)
		if err != nil {
			t.Fatal(err)
		}
		ran := false
		one.RunE = func(*cobra.Command, []string) error { ran = true; return nil }
		r.SetArgs(c.args)
		code := exitFor(r.Execute())
		want := ending.Code(ending.Failed)
		if c.ran {
			want = 0
		}
		if ran != c.ran || code != want {
			t.Errorf("%s: ran %v with exit %d, want %v with %d", c.name, ran, code, c.ran, want)
		}
	}
}

// Every command that writes waits for an Engine that is being restarted
// before it looks for its fleet, and is refused as not ready where it stays
// away; the Engine's own commands wait for nothing, since one of them is what
// brings it back, and a read waits for nothing.
//
// What it costs when this fails: a start, a stop or a park made during an
// install is refused with words that send a person to start an Engine that is
// on its way back, or the command that starts it waits for itself.
//
// Serial: it swaps the Engine's wiring and the environment.
func TestEveryCommandThatActsWaitsForAPlannedRestart(t *testing.T) {
	waits := away(t, true)
	t.Setenv("SKEIN_FILE", "")
	t.Setenv("SKEIN_PROJECT", "")
	t.Setenv("SKEIN_FLEET", "")
	t.Chdir(isolate.TempDir(t))
	acts := 0
	for _, c := range commandsOf(newRoot("", "")) {
		if err := c.ParseFlags(nil); err != nil {
			t.Fatal(err)
		}
		_, writes := c.Annotations[annotationApplyUsage]
		want, code := 0, 0
		if writes && c.Parent().Name() != names.Engine {
			want, code = 1, ending.Code(ending.NotReady)
			acts++
		}
		c.SetContext(t.Context())
		*waits = 0
		if got := exitFor(resolveRoster(c)); *waits != want || got != code {
			t.Errorf("%s: %d waits and exit %d, want %d and %d", c.CommandPath(), *waits, got, want, code)
		}
	}
	if acts < 15 {
		t.Errorf("only %d commands write: the tree was not walked", acts)
	}
}
