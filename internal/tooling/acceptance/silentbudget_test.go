//go:build cgo

package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/perf"
)

// silentAgents is the quiet fleet's size: each agent's session at its
// prompt, nothing queued and nothing due.
const silentAgents = 9

// quietSetup is how long a fleet may take to be made, its history written.
const quietSetup = 20 * time.Minute

// builders is a fleet's n agents, by name.
func builders(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("builder-%d", i+1)
	}
	return names
}

// The silent budget run: a real skein-engine, with the loop it runs inside,
// owning a fleet of silentAgents agents, each started through the stand-in
// tmux and sitting at its prompt, with nothing queued or due, and the
// skein-database it started, which holds the fleet's database. Once a
// round has ended after the loop's first, it samples the two for
// a window through the process table (perf.SampleQuiet) and prints the
// silent table: each figure, its limit in internal/tooling/perf/silent.json
// and the design's target. With SKEIN_BUDGET_SCALE=1 the window is ten
// minutes and a figure over its limit fails; without it the window is a
// minute, which prints the table and holds none, as the figures are rates.
// The CPU's limit is the runner's model's; on a model with none the table
// says the figure is not held, and the run is not red for it.
// The memory after a database's idle close is read last, with the fleet let
// go, and only by the run that holds the limits, as the close takes ten
// minutes more.
// That the limits go red on a regression is
// TestTheSilentBudgetRedsAPlantedRegression, and that each judge does is
// perf's TestEachSilentFigureRedsItsPlantedRegression.
//
// It runs only with SKEIN_BENCH=1.
//
// What it costs when this fails: an Engine or a skein-database that works or
// wakes while nothing happens passes the drain, and a quiet fleet costs its machine a
// share of a core all day, unseen until a person reads top.
func TestTheSilentBudgetHoldsAQuietFleet(t *testing.T) {
	t.Parallel()
	if os.Getenv("SKEIN_BENCH") != "1" {
		t.Log("silent budget   not run: it runs a real Engine on a quiet fleet only with SKEIN_BENCH=1")
		return
	}
	limits, err := perf.ReadSilentLimits()
	if err != nil {
		t.Fatal(err)
	}
	scale := os.Getenv("SKEIN_BUDGET_SCALE") == "1"
	window := time.Minute
	if scale {
		window = 10 * time.Minute
	}
	fleet := quietFleet(t, installedEngine(t, nil), silentAgents, nil)
	ctx, cancel := context.WithTimeout(t.Context(), window+idleWait+idleSettle+5*time.Minute)
	defer cancel()
	figs := fleet.atRest(ctx, t, window)
	figs = append(figs, fleet.rowsGained(ctx, t)...)
	calls, err := perf.CallFigures(ctx, fleet.hooks, perf.SilentTools, fleet.answer)
	if err != nil {
		t.Fatal(err)
	}
	figs = append(figs, calls...)
	if scale {
		figs = append(figs, fleet.idleMemory(ctx, t)...)
	} else {
		figs = append(figs, unreadIdle(fleet.watched, "read only with SKEIN_BUDGET_SCALE=1")...)
	}
	limits = limits.On(runnerCPU(t))
	t.Log("\n" + perf.SilentTable(fmt.Sprintf("silent budget: %d agents at their prompt, a window of %s", silentAgents, window), figs, limits))
	t.Log("silent budget   calls: the live part counts the entries the plugin runs and each real answer, not a child inside the hook process; those are held by the planted controls")
	if !scale {
		t.Log("silent budget   limits not held: a minute's window prints them, and SKEIN_BUDGET_SCALE=1 holds them over ten")
		return
	}
	for _, broken := range perf.CheckSilent(figs, limits) {
		t.Error(broken)
	}
}

// runnerCPU is this machine's CPU model, read as the hosted run's own "runner
// CPU:" line reads it, "" where the program that says it is not here or
// names none.
func runnerCPU(t *testing.T) string {
	t.Helper()
	lscpu, err := exec.LookPath("lscpu")
	if err != nil {
		t.Logf("silent budget   the CPU's model is not read: %v", err)
		return ""
	}
	out, code := isolate.Exec(t, "", nil, "", lscpu)
	if code != 0 {
		t.Logf("silent budget   the CPU's model is not read: exit %d:\n%s", code, out)
		return ""
	}
	return perf.RunnerCPU(out)
}

// plantedWindow is how long the planted run is watched: every figure in it is
// a rate or a size, and each plant is many times what the window rounds off.
const plantedWindow = 2 * time.Minute

// silentPlants is what testdata/silentplant.go.txt adds to each figure, a
// little under what it does where the count is of the system's own making (a
// tick two of which share a wake-up) or its first and last fall outside the
// window. Memory's cross the design's targets, which are its limits.
func silentPlants() []perf.Plant {
	return []perf.Plant{
		{Name: perf.SilentCPU, Of: "engine", Adds: 0.5},
		{Name: perf.SilentWakeups, Of: "engine", Adds: 150},
		{Name: perf.SilentMemory, Of: "engine", Adds: 320},
		{Name: perf.SilentCPU, Of: "database", Adds: 0.5},
		{Name: perf.SilentWakeups, Of: "database", Adds: 150},
		{Name: perf.SilentMemory, Of: "database", Adds: 320},
		{Name: perf.SilentRows, Of: "ledger", Adds: 240}, {Name: perf.SilentRows, Of: "content", Adds: 240},
		{Name: perf.SilentRows, Of: perf.ShownTable, Adds: 20}, // one value, whose last write alone is counted: 30 an hour over plantedWindow
	}
}

// The silent budget's limits, in the run that holds them, go red on a
// regression: the same quiet fleet under a real skein-engine and
// skein-database built with testdata/silentplant.go.txt in them, sampled the same way, is
// over the limit of each figure the plant moves, by the plant's own size.
//
// Two figures are not planted here. The calls count the plugin's entries,
// which no regression in a program moves; the memory after the idle close
// would hold the run for the ten minutes a database takes to close. perf's
// tests plant both.
//
// It runs only with SKEIN_BENCH=1, apart from the quiet run, whose figures
// its load would move.
//
// What it costs when this fails: the hosted run stays green on an Engine or a
// skein-database that works, wakes, grows or writes while nothing happens.
func TestTheSilentBudgetRedsAPlantedRegression(t *testing.T) {
	t.Parallel()
	if os.Getenv("SKEIN_BENCH") != "1" {
		t.Log("silent budget   planted run not made: it runs a real Engine on a quiet fleet only with SKEIN_BENCH=1")
		return
	}
	limits, err := perf.ReadSilentLimits()
	if err != nil {
		t.Fatal(err)
	}
	fleet := quietFleet(t, plantedEngine(t), silentAgents, nil)
	ctx, cancel := context.WithTimeout(t.Context(), plantedWindow+2*time.Minute)
	defer cancel()
	figs := fleet.atRest(ctx, t, plantedWindow)
	figs = append(figs, fleet.rowsGained(ctx, t)...)
	limits = limits.On(runnerCPU(t))
	t.Log("\n" + perf.SilentTable(fmt.Sprintf("silent budget: a planted regression, %d agents at their prompt, a window of %s", silentAgents, plantedWindow), figs, limits))
	for _, through := range perf.CheckPlanted(figs, limits, silentPlants()) {
		t.Error(through)
	}
}

// plantedEngine is installedEngine with the plant built into skein-engine
// and into the skein-database beside it, by an overlay, so no shipped file
// holds it.
func plantedEngine(t *testing.T) string {
	t.Helper()
	root := repoRoot(t)
	plant := filepath.Join(root, "internal", "tooling", "acceptance", "testdata", "silentplant.go.txt")
	folder := isolate.TempDir(t)
	programs := []string{spec.EngineProgram, spec.DatabaseProgram}
	replace := map[string]string{}
	for _, p := range programs {
		replace[filepath.Join(root, "cmd", p, "silentplant.go")] = plant
	}
	b, err := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(isolate.TempDir(t), "overlay.json")
	if err := os.WriteFile(overlay, b, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range programs {
		if out, code := isolate.Exec(t, root, nil, "", "go", "build", "-overlay", overlay, "-o", filepath.Join(folder, p), "./cmd/"+p); code != 0 {
			t.Fatalf("build the planted %s: exit %d:\n%s", p, code, out)
		}
	}
	skeinProgram.Install(t, folder, "skein")
	return filepath.Join(folder, programs[0])
}

// quietMachine is what the silent run holds of its fleet: the processes to
// watch, the Engine's and how it is ended with its skein-database, the plugin's
// hooks, the rows the fleet's database held at the window's start and the way
// to read it.
type quietMachine struct {
	dir     string
	env     map[string]string
	watched []perf.Watched
	end     func()
	again   func(context.Context) engineclient.Client // both programs started again after end, owning the fleet, warmed up
	state   string                                    // skein's state folder, where skein-database is found
	warm    time.Time                                 // when the window's Engine had warmed up, from which its rows count
	skein   string                                    // the release's skein, which started the sessions
	hooks   []byte                                    // what their plugin's hooks.json holds
	before  map[string]int64                          // what the database held after the cold cycle
	cold    map[string]int64                          // what the cold cycle gained: one restart, no window
	rows    perf.ReadRows
	shown   func(context.Context) ([]spec.AgentShown, error) // what the fleet's database holds for a screen, with both programs ended
	answer  perf.Answer
}

// atRest is the memory of each process as the window starts, and what it
// costs over it.
func (m quietMachine) atRest(ctx context.Context, t *testing.T, window time.Duration) []perf.Figure {
	t.Helper()
	rest, err := perf.SampleMemory(perf.SilentMemory, m.watched, perf.ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	figs, err := perf.SampleQuiet(ctx, m.watched, window, perf.ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	return append(figs, rest...)
}

// idleWait is how long the run waits for the database of a fleet let go to
// close from disuse: the ten minutes one goes unused and the minute between
// skein-database's looks, with a minute over.
const idleWait = 12 * time.Minute

// idleSettle is how long after the close the memory is read. Go hands back
// what it freed over the next collection, forced every two minutes, so a read
// at the close is of memory on its way out.
const idleSettle = 3 * time.Minute

// idleMemory is the memory of both programs, started again, once the fleet is
// let go and its database has closed from disuse. An owned fleet's never does,
// as its loop writes a line each round. The database is seen open first, by
// the name skein-database calls it: a name nothing is listed by reads as
// closed at once. One still open after idleWait leaves the figures unread,
// since a reading with it open is the at-rest one.
func (m quietMachine) idleMemory(ctx context.Context, t *testing.T) []perf.Figure {
	t.Helper()
	client := m.again(ctx)
	watched := quietProcesses(ctx, t, client, m.state, "tidy")
	if !databaseOpen(ctx, t, client) {
		t.Fatal("the database of a fleet the Engine owns is not listed as open, so its close can't be seen")
	}
	sayMemory(t, "before the fleet is let go", watched)
	if _, err := client.LetGo(ctx, "tidy"); err != nil {
		t.Fatalf("let tidy go: %v", err)
	}
	began := time.Now()
	waited, stop := context.WithTimeout(ctx, idleWait)
	defer stop()
	for databaseOpen(ctx, t, client) {
		if waited.Err() != nil {
			return unreadIdle(watched, fmt.Sprintf("the fleet's database was still open %s after the fleet was let go", idleWait))
		}
		aSecond(ctx, t)
	}
	t.Logf("silent budget   the fleet's database closed %s after it was let go", time.Since(began).Round(time.Second))
	sayMemory(t, "at the close", watched)
	settled, done := context.WithTimeout(ctx, idleSettle)
	defer done()
	for settled.Err() == nil {
		aSecond(ctx, t)
		if databaseOpen(ctx, t, client) {
			return unreadIdle(watched, "the fleet's database was opened again after its idle close")
		}
	}
	figs, err := perf.SampleMemory(perf.SilentMemoryIdle, watched, perf.ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	return figs
}

// sayMemory logs each program's memory now, a step on the way to the idle
// figures, which no limit holds.
func sayMemory(t *testing.T, when string, watched []perf.Watched) {
	t.Helper()
	figs, err := perf.SampleMemory(perf.SilentMemoryIdle, watched, perf.ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range figs {
		t.Logf("silent budget   %s's memory %s: %.4g MB, read %t %s", f.Of, when, f.Value, f.Read, f.Unread)
	}
}

// unreadIdle is the idle memory of each of watched, unread for why.
func unreadIdle(watched []perf.Watched, why string) []perf.Figure {
	out := make([]perf.Figure, 0, len(watched))
	for _, w := range watched {
		out = append(out, perf.MemoryFigure(perf.SilentMemoryIdle, w.Of, perf.PidRead{MemoryUnread: why}))
	}
	return out
}

// databaseOpen is whether the Engine lists tidy's database as open. Asked each
// second, it also keeps an Engine that owns no fleet from its rest.
func databaseOpen(ctx context.Context, t *testing.T, client engineclient.Client) bool {
	t.Helper()
	own, err := client.OwnRun(ctx)
	if err != nil {
		t.Fatalf("the Engine's own run: %v", err)
	}
	return slices.ContainsFunc(own.Databases, func(d spec.EngineDatabase) bool { return d.Name == spec.DatabaseNameOf("tidy") })
}

// aSecond waits one, or fails the test where ctx ends first.
func aSecond(ctx context.Context, t *testing.T) {
	t.Helper()
	select {
	case <-ctx.Done():
		t.Fatalf("the wait for the idle memory: %v", ctx.Err())
	case <-time.After(time.Second):
	}
}

// rowsGained ends the Engine and skein-database, which holds the fleet's
// database while it runs, and is the rows each table gained since the Engine
// warmed up. Every figure that needs the two up is read before it. The rows a screen shows are
// written over in place, so theirs is the values written since then.
func (m quietMachine) rowsGained(ctx context.Context, t *testing.T) []perf.Figure {
	t.Helper()
	took := time.Since(m.warm)
	m.end()
	after, err := m.rows(ctx)
	if err != nil {
		return []perf.Figure{{Name: perf.SilentRows, Of: "fleet", Unread: fmt.Sprintf("the second read failed: %v", err)}}
	}
	figs := perf.RowFiguresNet(m.before, after, m.cold, took)
	shown, err := m.shown(ctx)
	if err != nil {
		return perf.WithShown(figs, perf.Figure{Name: perf.SilentRows, Of: perf.ShownTable, Unread: err.Error()})
	}
	for _, w := range perf.ShownWrites(shown, m.warm) {
		t.Logf("silent budget   written: %s", w)
	}
	return perf.WithShown(figs, perf.ShownFigure(shown, builders(silentAgents), m.warm, took))
}

// quietFleet is the silent run's machine, on engineProgram: the Engine up, the fleet's
// size agents started and at their prompt, the Engine owning the
// fleet, and a round ended after its first, a cold start's, which the
// window leaves out. Its processes are the Engine and the skein-database it
// started, as the sampler watches them. Both are ended and started again
// around each read of the fleet's database, as skein-database holds the file
// while it runs and outlives its Engine: what the window's rows count is what
// the fleet's database gained from that read. fill, where it is given, writes
// the fleet a history with both ended, before the cold cycle.
func quietFleet(t *testing.T, engineProgram string, size int, fill func(context.Context, map[string]string)) quietMachine {
	t.Helper()
	release := filepath.Dir(engineProgram)
	testkit.Build("cmd/skein-hook").Install(t, release, "skein-hook") // beside skein, whose hooks run skein itself without it
	dir, env, run := unkeptFleetMachine(t)
	ctx, cancel := context.WithTimeout(t.Context(), quietSetup)
	defer cancel()
	env[clitest.VarState] = testkit.ShortDir(t)                   // the Engine's socket is in the state folder, held to a socket path's length
	t.Cleanup(func() { enginetest.EndDatabase(t, stateOf(env)) }) // before the Engine's, so it runs after it
	engine, client := engineUp(ctx, t, engineProgram, dir, env)
	end := func() {
		t.Helper()
		if r := engine.Stop(); r.Code != 0 {
			t.Fatalf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
		}
		enginetest.EndDatabase(t, stateOf(env))
	}
	if r := run("fleet", "init", "--name", "tidy", "--repo", "me/tidy"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env[clitest.VarData], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder-1"))
	for _, name := range builders(size)[1:] { // init wrote the first
		pushed(t, filepath.Join(agents, name))
		if r := run("agent", "add", name, "--kind", "builder"); r.Code != 0 {
			t.Fatalf("add %s: exit %d:\n%s", name, r.Code, r.Out())
		}
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	grown := strings.Replace(string(b), "cap      = 1\n", fmt.Sprintf("cap      = %d\n", size), 1)
	if err := os.WriteFile(roster, []byte(grown), 0o600); err != nil || grown == string(b) {
		t.Fatalf("the roster init wrote, its cap not raised (%v):\n%s", err, b)
	}
	if r := run("fleet", "init"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	skein := filepath.Join(release, "skein") // the release's own: its start writes the hooks it has sessions run
	if r := clitest.RunAt(t, skein, dir, env, "fleet", "start"); r.Code != 0 || !strings.Contains(r.Out(), fmt.Sprintf("%d started", size)) {
		t.Fatalf("up: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatalf("own tidy: %v\n%s", err, engine.Out())
	}
	warmUp(ctx, t, client)

	home := clitest.Home(t)
	open := func(ctx context.Context) (*store.Writer, error) {
		d, err := dirs.ReadHere(func(k string) string {
			if k == clitest.VarHome {
				return home
			}
			return env[k]
		})
		if err != nil {
			return nil, err
		}
		return store.OpenFleetWriter(ctx, d, "tidy")
	}
	rows := func(ctx context.Context) (map[string]int64, error) {
		db, err := open(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = db.Close() }()
		return db.TableRows(ctx)
	}
	shown := func(ctx context.Context) ([]spec.AgentShown, error) {
		db, err := open(ctx)
		if err != nil {
			return nil, err
		}
		defer func() { _ = db.Close() }()
		return db.AgentsShown(ctx, "tidy")
	}
	end()
	if fill != nil {
		fill(ctx, env)
	}
	first, err := rows(ctx)
	if err != nil {
		t.Fatalf("the fleet's rows before the cold cycle: %v", err)
	}
	again := func(ctx context.Context) engineclient.Client {
		t.Helper()
		engine, client = engineUp(ctx, t, engineProgram, dir, env)
		if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: roster}); err != nil {
			t.Fatalf("own tidy again: %v\n%s", err, engine.Out())
		}
		warmUp(ctx, t, client)
		return client
	}
	// The cold cycle: a restart of both, the first rounds, a stop, with no window.
	// What it gained is what each restart gains, which the window's figure
	// takes off.
	again(ctx)
	end()
	cycled, err := rows(ctx)
	if err != nil {
		t.Fatalf("the fleet's rows after the cold cycle: %v", err)
	}
	cold := map[string]int64{}
	for table, n := range cycled {
		cold[table] = n - first[table]
	}
	again(ctx)
	warm := time.Now()

	plugin := startedHooks(t, env)
	answer := func(ctx context.Context, tool string, _ *perf.CallRuns) error {
		in := `{"session_id": "silent", "hook_event_name": "PreToolUse", "tool_name": "` + tool + `", "tool_input": {}}`
		if r := clitest.RunStdin(t, dir, env, in, "hook", "claude", "PreToolUse"); r.Code != 0 { //nolint:contextcheck // clitest runs the built binary under its own timeout, with no context to take
			return fmt.Errorf("the hook answered with exit %d:\n%s", r.Code, r.Out())
		}
		return nil
	}
	return quietMachine{dir: dir, env: env, watched: quietProcesses(ctx, t, client, stateOf(env), "tidy"), end: end, again: again, state: stateOf(env), warm: warm, skein: skein, hooks: plugin, before: cycled, cold: cold, rows: rows, shown: shown, answer: answer}
}

// startedHooks is the hooks.json of the plugin the sessions on env's tmux
// were started with: what a start wrote, never one made here, which would
// name what this test thinks a release runs.
func startedHooks(t *testing.T, env map[string]string) []byte {
	t.Helper()
	words := strings.Fields(calls(t, env))
	var dirs []string
	for i, w := range words[:max(len(words)-1, 0)] {
		if w == "--plugin-dir" {
			dirs = append(dirs, strings.Trim(words[i+1], `'"`))
		}
	}
	slices.Sort(dirs)
	if dirs = slices.Compact(dirs); len(dirs) != 1 {
		t.Fatalf("the sessions were started with the plugins %q, want the release's one", dirs)
	}
	b, err := os.ReadFile(filepath.Join(dirs[0], "hooks", "hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// warmUp waits for the loop's first round and one after it, the cold
// start's and a steady one, which the window leaves out.
func warmUp(ctx context.Context, t *testing.T, client engineclient.Client) {
	t.Helper()
	first := workerRounds(ctx, t, client, time.Time{})
	_ = workerRounds(ctx, t, client, first[len(first)-1].At)
}

// quietProcesses are the two processes a quiet fleet runs: the Engine's, which
// runs fleet's loop inside it, as the Engine says them, and skein-database's,
// as it says itself. No process of the fleet's own is there to watch.
func quietProcesses(ctx context.Context, t *testing.T, client engineclient.Client, state, fleet string) []perf.Watched {
	t.Helper()
	own, err := client.OwnRun(ctx)
	if err != nil {
		t.Fatalf("the Engine's own run: %v", err)
	}
	engine, loop := 0, 0
	for _, p := range own.Processes {
		switch {
		case p.Role == spec.ProcessEngine:
			engine = p.PID
		case p.Fleet == fleet && p.Role == spec.ProcessLoop:
			loop = p.PID
		case p.Fleet == fleet:
			t.Fatalf("%s has a process of its own: %+v", fleet, p)
		}
	}
	if engine == 0 || loop != engine {
		t.Fatalf("the Engine's processes: %+v, want the Engine with %s's loop in it", own.Processes, fleet)
	}
	database := databaseclient.At(state)
	defer database.Close()
	h, err := database.Health(ctx)
	if err != nil || h.PID == 0 || h.PID == engine {
		t.Fatalf("skein-database beside the Engine, process %d: %+v, %v", engine, h, err)
	}
	return []perf.Watched{{Of: "engine", PID: engine}, {Of: "database", PID: h.PID}}
}
