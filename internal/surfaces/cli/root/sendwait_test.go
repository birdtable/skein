package root

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/projectfake"
	"github.com/birdtable/skein/internal/registry"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// restarts is an Engine away in a planned restart: its registry of projects
// answers nothing until it was waited for, and then only where it comes back.
type restarts struct {
	spec.EngineDoor
	spec.EngineTraces
	rows *projectfake.Projects
	back bool
}

func (r restarts) Restarting(time.Time) bool { return r.rows.Down != nil }

func (r restarts) Await(context.Context, time.Time) error {
	if !r.back {
		return spec.ErrEngineDown
	}
	r.rows.Down = nil
	return nil
}

// A send made while the Engine restarts waits for it before it looks for its
// fleet, which the Engine's registry names: by SKEIN_PROJECT, as an agent's
// session has it, and by --project. Where the Engine stays away the send is
// refused as not ready, safe to try again, and never runs.
//
// What it costs when this fails: an agent that sends during an install is
// told its own fleet is not a registered project, and its note is lost.
//
// Serial: it swaps the Engine's wiring and the environment.
func TestASendWaitsForARestartBeforeItLooksForItsFleet(t *testing.T) {
	wasDirs, wasDoor, wasTraces := cmd.ReadDirs, cmd.EngineDoor, cmd.EngineTraces
	t.Cleanup(func() { cmd.ReadDirs, cmd.EngineDoor, cmd.EngineTraces = wasDirs, wasDoor, wasTraces })
	t.Setenv("SKEIN_FILE", "")
	t.Setenv("SKEIN_AGENT", "builder")
	t.Chdir(isolate.TempDir(t)) // an agent's worktree holds no skein.toml
	for _, c := range []struct {
		name, project string
		args          []string
		back          bool
		code          int
	}{
		{name: "SKEIN_FLEET", project: "tidy", back: true},
		{name: "--fleet", args: []string{"--fleet", "tidy"}, back: true},
		{name: "the Engine stays away", project: "tidy", code: ending.Code(ending.NotReady)},
	} {
		d := paths.Dirs{State: isolate.TempDir(t)}
		rows := projectfake.Wire(t, d.State)
		want := filepath.Join(d.State, "tidy", "skein.toml")
		if _, err := registry.Register(d, "tidy", want, time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
		rows.Down = spec.ErrEngineDown
		away := restarts{rows: rows, back: c.back}
		cmd.ReadDirs = func() (paths.Dirs, error) { return d, nil }
		cmd.EngineDoor = func(string) spec.EngineDoor { return away }
		cmd.EngineTraces = func(string) spec.EngineTraces { return away }
		t.Setenv("SKEIN_FLEET", c.project)

		r := newRoot("", "")
		send, _, err := r.Find(names.Argv(names.Send))
		if err != nil {
			t.Fatal(err)
		}
		got := "" // the roster the send is handed
		send.RunE = func(c *cobra.Command, _ []string) error { got = file(c); return nil }
		r.SetArgs(append(append(names.Argv(names.Send), "builder", "the review is yours", "--apply"), c.args...))
		if code := exitFor(r.Execute()); code != c.code {
			t.Errorf("%s: exit %d, want %d", c.name, code, c.code)
		}
		if c.code != 0 {
			want = ""
		}
		if got != want {
			t.Errorf("%s: the send ran on %q, want %q", c.name, got, want)
		}
	}
}
