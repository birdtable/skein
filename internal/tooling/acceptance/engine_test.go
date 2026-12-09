//go:build cgo

package acceptance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/store"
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
// release lays it out, with worker beside it as skein: the program the
// Engine runs as each fleet's worker. worker nil is the skein the tests run.
func installedEngine(t *testing.T, worker func(folder string)) string {
	t.Helper()
	folder := isolate.TempDir(t)
	engine := enginetest.Program.Install(t, folder, "skein-engine")
	if worker == nil {
		skeinProgram.Install(t, folder, "skein")
	} else {
		worker(folder)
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
	env["XDG_RUNTIME_DIR"] = testkit.ShortDir(t) // the Engine's socket is in the run folder, held to a socket path's length
	enginetest.PageOfItsOwn(ctx, t, env)
	p := clitest.StartOther(t, engine, dir, env)
	client := engineclient.AtSocket(filepath.Join(env["XDG_STATE_HOME"], "skein"))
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
// and claude: a person's up --apply starts builder in its one round, the
// running skein-engine is told to own the fleet, as up --apply --watch's
// hand-over has it, the Engine runs the fleet's worker, the skein beside
// it, whose round reads builder running and sends its row over the socket,
// with the fleet's Orchestrator row, this machine, before it, and the
// Engine's one writer commits both into the fleet's database, where they
// are read once the Engine has stopped.
//
// What it costs when this fails: every piece passes its own test, and the
// fleet's database still holds no agent, or no Orchestrator, because one
// hand-over between the worker, the client, the socket and the writer is
// not made.
func TestARoundsAgentStateReachesTheEnginesDatabase(t *testing.T) {
	t.Parallel()
	dir, env, run := unkeptFleetMachine(t)
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine's socket is in the state folder, held to a socket path's length
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	pushed(t, filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents", "builder"))
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	engine, client := engineUp(ctx, t, installedEngine(t, nil), dir, env)
	state := filepath.Join(env["XDG_STATE_HOME"], "skein")

	if r := run("up", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), "started 1") {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: filepath.Join(dir, "skein.toml")}); err != nil {
		t.Fatalf("own tidy: %v\n%s", err, engine.Out())
	}
	machine := event.LocalMachine()
	for {
		err := client.SeeAgent(ctx, "tidy", machine, "builder", time.Now())
		if err == nil {
			break
		}
		if !errors.Is(err, spec.ErrNoAgentState) {
			t.Fatalf("builder's sign of life: %v\nthe Engine said:\n%s", err, engine.Out())
		}
		select {
		case <-ctx.Done():
			log, _ := os.ReadFile(filepath.Join(state, "tidy", "watch.log"))
			t.Fatalf("no row for builder within 2 minutes of up: the Engine said:\n%s\nthe worker's log:\n%s", engine.Out(), log)
		case <-time.After(100 * time.Millisecond):
		}
	}
	if r := engine.Stop(); r.Code != 0 || !strings.Contains(r.Stdout, "stopped") {
		t.Fatalf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}

	home := clitest.Home(t)
	d, err := dirs.ReadHere(func(k string) string {
		if k == "HOME" {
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
		t.Fatalf("tidy's agent states: %+v, %v; want builder's alone", rows, err)
	}
	if g := rows[0]; g.Agent != "builder" || g.Machine != machine || g.State != spec.AgentRunning || g.Session == "" || g.Launcher != "tmux" || g.Seen.IsZero() {
		t.Errorf("builder's row: %+v, want it running on %s under tmux, in its session, seen", g, machine)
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

// One fleet's worker that keeps ending ends no other, on the built
// skein-engine: of two fleets it owns, the worker of one ends 1 at each
// start and is run again, while the other's, started once, runs on, and
// the Engine answers throughout and stops with 0.
//
// What it costs when this fails: one project's broken roster or crashing
// round takes every other project on the machine down with it.
func TestOneFleetsEndingWorkerLeavesTheOthersRunning(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_CONFIG_HOME": filepath.Join(home, "c"), "XDG_DATA_HOME": filepath.Join(home, "d")}
	rosters, starts := isolate.TempDir(t), isolate.TempDir(t)
	roster := func(name string) string {
		f := filepath.Join(rosters, name, "skein.toml")
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("[project]\nname = \""+name+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	crashes, steady := roster("crashes"), roster("steady")
	crashed, ran := filepath.Join(starts, "crashes"), filepath.Join(starts, "steady")
	engine := installedEngine(t, func(folder string) {
		fake.Program(t, folder, "skein",
			fake.When("*engine web*", fake.Sleep(10*time.Minute)), // Skein Web, which is no fleet's worker
			fake.When("*--fleet "+crashes+"*", fake.AppendFile(crashed, "start\n"), fake.Exit(1)),
			fake.AppendFile(ran, "start\n"), fake.Sleep(10*time.Minute))
	})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	p, client := engineUp(ctx, t, engine, isolate.TempDir(t), env)
	for name, file := range map[string]string{"crashes": crashes, "steady": steady} {
		if _, err := client.Own(ctx, spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatalf("own %s: %v\n%s", name, err, p.Out())
		}
	}
	lines := func(f string) int {
		b, _ := os.ReadFile(f)
		return strings.Count(string(b), "\n")
	}
	for lines(crashed) < 3 {
		select {
		case <-ctx.Done():
			t.Fatalf("the ending worker ran %d times in 2 minutes, want 3:\n%s", lines(crashed), p.Out())
		case <-time.After(200 * time.Millisecond):
		}
	}
	if err := client.Up(ctx); err != nil {
		t.Errorf("the Engine, with one worker ending: %v", err)
	}
	if n := lines(ran); n != 1 {
		t.Errorf("the steady fleet's worker started %d times while the other ended, want once:\n%s", n, p.Out())
	}
	if r := p.Stop(); r.Code != 0 {
		t.Errorf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}
}
