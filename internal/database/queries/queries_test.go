//go:build cgo

package queries_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/database/queries"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// TestMain keeps the run's environment out of the tests.
func TestMain(m *testing.M) {
	code, err := testkit.Main(m)
	if err != nil {
		panic(err) // the isolation could not be made or taken down
	}
	os.Exit(code)
}

// The measure the design holds the questions to: 220 agents in 4 fleets.
const (
	fleets = 4
	each   = 55
)

func databases(t *testing.T) queries.Databases {
	t.Helper()
	ctx, dirs := t.Context(), paths.Dirs{State: isolate.TempDir(t)}
	machine, err := store.OpenMachineWriter(ctx, dirs)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = machine.Close() })
	open := map[string]queries.FleetRows{}
	for f := range fleets {
		name := fmt.Sprintf("acme-%d", f)
		w, err := store.OpenFleetWriter(ctx, dirs, name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.Close() })
		var shown []spec.AgentShown
		for i := range each {
			s := spec.AgentShown{Agent: fmt.Sprintf("builder-%02d", i), State: &spec.ShownState{State: "working"}}
			if i == 0 {
				s.State, s.Need = nil, &spec.ShownNeed{Need: "waiting on you", Why: "a prompt"}
			}
			shown = append(shown, s)
		}
		if err := errors.Join(w.ShowAgents(ctx, name, shown),
			machine.PutProject(ctx, spec.ProjectEntry{Name: name, File: filepath.Join(dirs.State, name, "skein.toml")})); err != nil {
			t.Fatal(err)
		}
		line := fmt.Sprintf(`{"v":1,"at":%q,"machine":"box","project":%q,"agent":"hub","action":"send"}`,
			time.Now().UTC().Format(time.RFC3339), name)
		if err := w.RecordLine(ctx, name, []byte(line)); err != nil {
			t.Fatal(err)
		}
		open[name] = w
	}
	return queries.Databases{
		Machine: machine, Host: "box", Now: time.Now,
		Fleet: func(_ context.Context, name string) (queries.FleetRows, error) {
			if name == "acme-3" {
				return nil, errors.New("it won't open")
			}
			return open[name], nil
		},
	}
}

func TestEachQuestionAnswersWithWhatItCovers(t *testing.T) {
	t.Parallel()
	db := databases(t)
	for _, name := range queries.Names() {
		start := time.Now()
		got, err := queries.Answered(t.Context(), db, queries.Ask{Name: name, Fleet: "acme-0", Agent: "builder-01"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		t.Logf("%s took %v", name, time.Since(start))
		if got.AsOf.IsZero() || got.Covers.Says == "" {
			t.Errorf("%s says neither as of when nor what it covers: %+v", name, got)
		}
		switch name {
		case queries.Fleets:
			if len(got.Fleets) != fleets-1 || got.Fleets[0].Agents != each || got.Fleets[0].Needs != 1 ||
				got.Fleets[0].States["working"] != each-1 || got.Fleets[0].States["unread"] != 1 {
				t.Errorf("fleets: %+v", got.Fleets)
			}
			if len(got.Covers.Unread) != 1 || got.Covers.Unread[0].Fleet != "acme-3" {
				t.Errorf("the fleet that won't open: %+v", got.Covers)
			}
		case queries.Agents:
			if len(got.Agents) != each {
				t.Errorf("agents: %d", len(got.Agents))
			}
		case queries.Agent:
			if len(got.Agents) != 1 || got.Agents[0].Agent != "builder-01" {
				t.Errorf("agent: %+v", got.Agents)
			}
		case queries.Needs:
			if len(got.Needs) != fleets-1 {
				t.Errorf("needs: %+v", got.Needs)
			}
		case queries.History:
			if len(got.History) != 1 {
				t.Errorf("history: %s", got.History)
			}
		case queries.Computer:
			if got.Computer.Fleets != fleets {
				t.Errorf("computer: %+v", got.Computer)
			}
		}
	}
}

func TestAnUnknownNameIsRefused(t *testing.T) {
	t.Parallel()
	db := databases(t)
	for _, a := range []queries.Ask{
		{Name: "fleet; DELETE"},
		{Name: queries.Agents, Fleet: "tidy"},
		{Name: queries.Agent, Fleet: "acme-0", Agent: "hub"},
	} {
		if _, err := queries.Answered(t.Context(), db, a); !errors.Is(err, queries.ErrUnknownName) {
			t.Errorf("%+v: %v", a, err)
		}
	}
}
