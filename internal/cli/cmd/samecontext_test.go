package cmd

import (
	"path/filepath"
	"testing"
	"time"

	runclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// Status and the app say one figure for each agent's context: the round's
// reading of the transcripts, which status prints and the round puts in the
// agent's row, where the app's reader, as the binary makes it, takes it.
//
// What it costs when this fails: status says an agent's context is nearly
// full and the app that it has room, and its work is handed over too late.
func TestContextIsOneFigureInStatusAndTheApp(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineShown and sets the environment
	cfg := readtest.Config(t)
	table := readtest.Table()
	swap(t, &liveness, func(pid int, start string) spec.Tri {
		if table.Alive(pid, start) {
			return spec.Yes
		}
		return spec.No
	})
	swap(t, &EngineReads, func(string) spec.EngineReads { return engineReads{} })
	reads, err := runclaude.Records{Dir: filepath.Join(cfg.ClaudeDir, "sessions")}.Sessions(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f, err := rostertree.LoadRoster(envDirs(t), filepath.Join(readtest.Root(), "acme", "skein.toml"))
	if err != nil {
		t.Fatal(err)
	}
	f.Home = readtest.Home() // absolute on this system, as the view's roster and the records have it
	st := statusRead{dirs: envDirs(t)}.report(t.Context(), f, reads)
	readContexts(t.Context(), f, &st, []spec.Home{{Dir: cfg.ClaudeDir}}, readtest.Now, contextLimits(envDirs(t), f))

	kept := &keptShown{}
	for _, a := range st.Agents {
		kept.rows = append(kept.rows, spec.AgentShown{Agent: a.Name, Context: a.shownContext()})
	}
	swap(t, &EngineShown, func(string) spec.ShownAgents { return kept })
	wired, err := machineReaderConfig(envDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Shown = wired.Shown; cfg.Shown == nil {
		t.Fatal("the app's reader is handed no rows")
	}
	s, err := read.New(cfg).Snapshot(t.Context(), "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	app := map[string][2]int{}
	for _, a := range s.Agents {
		app[a.Name] = figure(nil, 0)
		if a.Context != nil {
			app[a.Name] = figure(a.Context.Used, a.Context.Limit)
		}
	}
	for _, a := range st.Agents {
		if got, want := app[a.Name], figure(a.Context, a.ContextLimit); got != want {
			t.Errorf("%s: status says %d of %d, the app %d of %d (-1 is unread)", a.Name, want[0], want[1], got[0], got[1])
		}
	}
	if app["hub"] != [2]int{161408, 400_000} {
		t.Errorf("hub's context is %v, want its transcript's 161408 of 400000", app["hub"])
	}
}

// figure is a context's tokens, -1 for unread, and its limit.
func figure(used *int, limit int) [2]int {
	if used == nil {
		return [2]int{-1, limit}
	}
	return [2]int{*used, limit}
}
