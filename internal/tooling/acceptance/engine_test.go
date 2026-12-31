//go:build cgo

package acceptance

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skeinProgram is the skein clitest runs, the same build; engineProgram,
// skein-engine's, is enginetest's.
var skeinProgram = testkit.Build("cmd/skein") //nolint:gochecknoglobals // clitest's build, by the same key

// installedEngine is skein-engine copied into a folder of t's own, as a
// release lays it out, with skein beside it: the program the Engine runs as
// Skein Web and names for the hooks of the agents it starts. skein writes
// that program into the folder; nil is the skein the tests run.
func installedEngine(t *testing.T, skein func(folder string)) string {
	t.Helper()
	folder := isolate.TempDir(t)
	engine := enginetest.Program.Install(t, folder, "skein-engine")
	enginetest.Database.Install(t, folder, spec.DatabaseProgram)
	if skein == nil {
		skeinProgram.Install(t, folder, "skein")
	} else {
		skein(folder)
	}
	return engine
}

// engineUp starts engine in dir with env, and is its client once it
// answers. A system it can't start on, with no Unix socket or no cgo,
// skips the test.
func engineUp(ctx context.Context, t *testing.T, engine, dir string, env map[string]string) (*clitest.Process, engineclient.Client) {
	t.Helper()
	return engineAnswering(ctx, t, engine, dir, env, nil)
}

// engineAnswering is engineUp where an answer that is the error answer counts
// as up: an Engine of another door number answers this process's client
// with spec.ErrDoorMismatch.
func engineAnswering(ctx context.Context, t *testing.T, engine, dir string, env map[string]string, answer error) (*clitest.Process, engineclient.Client) {
	t.Helper()
	env[clitest.VarRun] = testkit.ShortDir(t) // the Engine's socket is in the run folder, held to a socket path's length
	enginetest.MachineOfItsOwn(t, env)
	p := clitest.StartOther(t, engine, dir, env)
	client := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein"))
	if err := client.Await(ctx, time.Now().Add(30*time.Second)); err != nil && (answer == nil || !errors.Is(err, answer)) {
		out := p.Out()
		if strings.Contains(out, door.ErrNotHere.Error()) || strings.Contains(out, "built without cgo") {
			t.Skipf("skein-engine can't start on this system, and said why: %s", out) //nolint:forbidigo // tests.admission.5: a system without a Unix socket or cgo refuses the start, and its line is what this holds
		}
		t.Fatalf("skein-engine did not answer: %v\n%s", err, out)
	}
	return p, client
}

// The whole way an agent's state takes, with nothing faked on it but tmux
// and claude: a person's fleet start starts builder and hands the fleet to the
// running skein-engine, the
// Engine runs the fleet's worker inside itself, whose round reads builder
// running and puts its row, with the fleet's Orchestrator row, this machine,
// before it, and the Engine's one writer commits both into the fleet's database, where they are read once the
// Engine has stopped.
//
// What it costs when this fails: every piece passes its own test, and the
// fleet's database still holds no agent, or no Orchestrator, because one
// hand-over between the worker and the writer is not made.
func TestARoundsAgentStateReachesTheEnginesDatabase(t *testing.T) {
	t.Parallel()
	dir, env, run := fleetMachine(t)
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env[clitest.VarData], "skein", "tidy", "agents", "builder-1"))

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("fleet", "start"); r.Code != 0 || !strings.Contains(r.Out(), "1 started") {
		t.Fatalf("up: exit %d:\n%s", r.Code, r.Out())
	}
	log := keptByTheEngine(t, dir, env, run)
	client := engineclient.AtSocket(filepath.Join(env[clitest.VarState], "skein"))
	machine := event.LocalMachine()
	for {
		err := client.SeeAgent(ctx, "tidy", machine, "builder-1", time.Now())
		if err == nil {
			break
		}
		if !errors.Is(err, spec.ErrNoAgentState) {
			t.Fatalf("builder-1's sign of life: %v\nthe Engine said:\n%s", err, enginetest.Output(env))
		}
		select {
		case <-ctx.Done():
			t.Fatalf("no row for builder-1 within 2 minutes of up: the Engine said:\n%s\nthe worker's log:\n%s", enginetest.Output(env), log())
		case <-time.After(100 * time.Millisecond):
		}
	}
	enginetest.Stop(t, env)

	home := clitest.Home(t)
	d, err := dirs.ReadHere(func(k string) string {
		if k == clitest.VarHome {
			return home
		}
		return env[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenFleetWriter(t.Context(), d, "tidy")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.AgentStates(t.Context(), "tidy")
	if err != nil || len(rows) != 1 {
		t.Fatalf("tidy's agent states: %+v, %v; want builder-1's alone", rows, err)
	}
	if g := rows[0]; g.Agent != "builder-1" || g.Machine != machine || g.State != spec.AgentRunning || g.Session == "" || g.Launcher != "tmux" || g.Seen.IsZero() {
		t.Errorf("builder-1's row: %+v, want it running on %s under tmux, in its session, seen", g, machine)
	}
	orchestratedHere(t, db, machine)
}

// orchestratedHere is tidy's Orchestrator in db: machine, since the
// worker's first round, speaking a protocol, handed from no one.
func orchestratedHere(t *testing.T, db *store.Writer, machine string) {
	t.Helper()
	o, ok, err := db.Orchestrator(t.Context(), "tidy")
	if err != nil || !ok || o.Place != spec.PlaceMachine || o.Machine != machine || o.Since.IsZero() || o.Protocol <= 0 || o.HandedFrom != "" {
		t.Errorf("tidy's Orchestrator: %+v, recorded %v, %v; want this machine, %s, since the worker's first round, speaking a protocol", o, ok, err, machine)
	}
}
