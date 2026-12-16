//go:build cgo

package acceptance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/engineclient"
	runtimeclaude "github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/engine/store"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/perf"
)

// silentAgents is the quiet fleet's size: each agent's session at its
// prompt, nothing queued and nothing due.
const silentAgents = 9

// The silent budget run: a real skein-engine and the worker it starts,
// owning a fleet of silentAgents agents, each started through the stand-in
// tmux and sitting at its prompt, with nothing queued or due. Once a
// round has ended after the worker's first, it samples the Engine and the worker for
// a window through the process table (perf.SampleQuiet) and prints the
// silent table: each figure, its limit in internal/tooling/perf/silent.json
// and the design's target. With SKEIN_BUDGET_SCALE=1 the window is ten
// minutes and a figure over its limit fails; without it the window is a
// minute, which prints the table and holds none, as the figures are rates.
// The controls that each figure goes red on its planted regression are
// perf's TestEachSilentFigureRedsItsPlantedRegression.
//
// It runs only with SKEIN_BENCH=1.
//
// What it costs when this fails: an Engine that works or wakes while
// nothing happens passes the drain, and a quiet fleet costs its machine a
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
	fleet := quietFleet(t)
	ctx, cancel := context.WithTimeout(t.Context(), window+idleWait+time.Minute)
	defer cancel()
	rest, err := perf.SampleMemory(perf.SilentMemory, fleet.watched, perf.ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	figs, err := perf.SampleQuiet(ctx, fleet.watched, window, perf.ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	idle, err := idleMemory(ctx, t, fleet.client, fleet.watched)
	if err != nil {
		t.Fatal(err)
	}
	figs = append(figs, append(rest, idle...)...)
	// The rows are read with the Engine stopped, as it holds the file
	// otherwise: the count taken at the window's start, and again once
	// the Engine has stopped cleanly after it and the memory figures,
	// which need it up.
	if r := fleet.engine.Stop(); r.Code != 0 {
		t.Fatalf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}
	after, err := fleet.rows(ctx)
	if err != nil {
		figs = append(figs, perf.Figure{Name: perf.SilentRows, Of: "fleet", Unread: fmt.Sprintf("the second read failed: %v", err)})
	} else {
		figs = append(figs, perf.RowFiguresNet(fleet.before, after, fleet.cold, window)...)
	}
	calls, err := perf.CallFigures(ctx, fleet.hooks, perf.SilentTools, fleet.answer)
	if err != nil {
		t.Fatal(err)
	}
	figs = append(figs, calls...)
	t.Log("\n" + perf.SilentTable(fmt.Sprintf("%d agents at their prompt, a window of %s", silentAgents, window), figs, limits))
	t.Log("silent budget   calls: the live part counts the entries the plugin runs and each real answer, not a child inside the hook process; those are held by the planted controls")
	if !scale {
		t.Log("silent budget   limits not held: a minute's window prints them, and SKEIN_BUDGET_SCALE=1 holds them over ten")
		return
	}
	for _, broken := range perf.CheckSilent(figs, limits) {
		t.Error(broken)
	}
}

// quietMachine is what the silent run holds of its fleet: the Engine and
// the worker to watch, the Engine's process, the plugin's hooks, the rows
// the fleet's database held at the window's start and the way to read it.
type quietMachine struct {
	watched []perf.Watched
	engine  *clitest.Process
	client  engineclient.Client
	hooks   []byte
	before  map[string]int64 // what the database held after the cold cycle
	cold    map[string]int64 // what the cold cycle gained: one restart, no window
	rows    perf.ReadRows
	answer  perf.Answer
}

// quietFleet is the silent run's machine: the Engine up, the fleet's
// silentAgents agents started and at their prompt, the Engine owning the
// fleet, and a round ended after its first, a cold start's, which the
// window leaves out. It is the Engine and the fleet's worker, as the sampler
// watches them. The Engine is stopped once and started again after the
// fleet's database is read, as the Engine holds the file while it runs: what
// the window's rows count is what the fleet's database gained from that read.
func quietFleet(t *testing.T) quietMachine {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine's socket is in the state folder, held to a socket path's length
	engineProgram := installedEngine(t, nil)
	engine, client := engineUp(ctx, t, engineProgram, dir, env)
	if r := run("init", "--project", "tidy", "--repo", "me/tidy", "--apply"); r.Code != 0 {
		t.Fatalf("init: exit %d:\n%s", r.Code, r.Out())
	}
	agents := filepath.Join(env["XDG_DATA_HOME"], "skein", "tidy", "agents")
	pushed(t, filepath.Join(agents, "builder"))
	for i := 2; i <= silentAgents; i++ {
		name := fmt.Sprintf("builder-%d", i)
		pushed(t, filepath.Join(agents, name))
		if r := run("add", name, "--kind", "builder", "--apply"); r.Code != 0 {
			t.Fatalf("add %s: exit %d:\n%s", name, r.Code, r.Out())
		}
	}
	roster := filepath.Join(dir, "skein.toml")
	b, _ := os.ReadFile(roster)
	grown := strings.Replace(string(b), "cap      = 1\n", fmt.Sprintf("cap      = %d\n", silentAgents), 1)
	if err := os.WriteFile(roster, []byte(grown), 0o600); err != nil || grown == string(b) {
		t.Fatalf("the roster init wrote, its cap not raised (%v):\n%s", err, b)
	}
	if r := run("setup", "--apply"); r.Code != 0 {
		t.Fatalf("setup: exit %d:\n%s", r.Code, r.Out())
	}
	if r := run("up", "--apply"); r.Code != 0 || !strings.Contains(r.Out(), fmt.Sprintf("started %d", silentAgents)) {
		t.Fatalf("up --apply: exit %d:\n%s", r.Code, r.Out())
	}
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatalf("own tidy: %v\n%s", err, engine.Out())
	}
	warmUp(ctx, t, client)

	home := clitest.Home(t)
	rows := func(ctx context.Context) (map[string]int64, error) {
		d, err := dirs.ReadHere(func(k string) string {
			if k == "HOME" {
				return home
			}
			return env[k]
		})
		if err != nil {
			return nil, err
		}
		db, err := store.OpenFleetWriter(ctx, d, "tidy")
		if err != nil {
			return nil, err
		}
		defer func() { _ = db.Close() }()
		return db.TableRows(ctx)
	}
	if r := engine.Stop(); r.Code != 0 {
		t.Fatalf("the Engine's stop: code %d:\n%s", r.Code, r.Stdout)
	}
	first, err := rows(ctx)
	if err != nil {
		t.Fatalf("the fleet's rows before the cold cycle: %v", err)
	}
	// The cold cycle: a restart, its first rounds, a stop, with no window.
	// What it gained is what each restart gains, which the window's figure
	// takes off.
	engine, client = engineUp(ctx, t, engineProgram, dir, env)
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatalf("own tidy for the cold cycle: %v\n%s", err, engine.Out())
	}
	warmUp(ctx, t, client)
	if r := engine.Stop(); r.Code != 0 {
		t.Fatalf("the Engine's stop after the cold cycle: code %d:\n%s", r.Code, r.Stdout)
	}
	cycled, err := rows(ctx)
	if err != nil {
		t.Fatalf("the fleet's rows after the cold cycle: %v", err)
	}
	cold := map[string]int64{}
	for table, n := range cycled {
		cold[table] = n - first[table]
	}
	engine, client = engineUp(ctx, t, engineProgram, dir, env)
	if _, err := client.Own(ctx, spec.Fleet{Name: "tidy", File: roster}); err != nil {
		t.Fatalf("own tidy again: %v\n%s", err, engine.Out())
	}
	warmUp(ctx, t, client)

	plugin, err := runtimeclaude.HooksJSON(hook.Plugin(filepath.Join(dir, "skein")))
	if err != nil {
		t.Fatalf("the plugin's hooks: %v", err)
	}
	answer := func(ctx context.Context, tool string, _ *perf.CallRuns) error {
		in := `{"session_id": "silent", "hook_event_name": "PreToolUse", "tool_name": "` + tool + `", "tool_input": {}}`
		if r := clitest.RunStdin(t, dir, env, in, "hook", "claude", "PreToolUse"); r.Code != 0 { //nolint:contextcheck // clitest runs the built binary under its own timeout, with no context to take
			return fmt.Errorf("the hook answered with exit %d:\n%s", r.Code, r.Out())
		}
		return nil
	}
	return quietMachine{watched: engineAndWorker(ctx, t, client, "tidy"), engine: engine, client: client, hooks: plugin, before: cycled, cold: cold, rows: rows, answer: answer}
}

// warmUp waits for the worker's first round and one after it, the cold
// start's and a steady one, which the window leaves out.
func warmUp(ctx context.Context, t *testing.T, client engineclient.Client) {
	t.Helper()
	first := workerRounds(ctx, t, client, time.Time{})
	_ = workerRounds(ctx, t, client, first[len(first)-1].At)
}

// idleWait is how long after the window the run waits for the fleet's
// database to close from disuse (the Engine's idle close) before it reads
// the memory a closed one leaves.
const idleWait = 2 * time.Minute

// idleMemory is the memory figures after the database's idle close: read
// once the Engine no longer lists the fleet's database among those it holds
// open, waiting up to idleWait for that. A database still open then did not
// close within the run (a worker's rounds use it), and the figures say so,
// unread, since a reading with it open is the at-rest figure again.
func idleMemory(ctx context.Context, t *testing.T, client engineclient.Client, watched []perf.Watched) ([]perf.Figure, error) {
	t.Helper()
	deadline := time.Now().Add(idleWait)
	for {
		own, err := client.OwnRun(ctx)
		if err != nil {
			return nil, fmt.Errorf("the Engine's own run: %w", err)
		}
		open := false
		for _, d := range own.Databases {
			open = open || d.Name == "tidy"
		}
		if !open {
			return perf.SampleMemory(perf.SilentMemoryIdle, watched, perf.ReadProcess)
		}
		if time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
	var out []perf.Figure
	for _, w := range watched {
		out = append(out, perf.MemoryFigure(perf.SilentMemoryIdle, w.Of, perf.PidRead{MemoryUnread: "the fleet's database did not close from disuse within the run"}))
	}
	return out, nil
}

// engineAndWorker is the Engine's process and fleet's worker, as the
// Engine says them.
func engineAndWorker(ctx context.Context, t *testing.T, client engineclient.Client, fleet string) []perf.Watched {
	t.Helper()
	own, err := client.OwnRun(ctx)
	if err != nil {
		t.Fatalf("the Engine's own run: %v", err)
	}
	var out []perf.Watched
	for _, p := range own.Processes {
		switch {
		case p.Role == spec.ProcessEngine:
			out = append([]perf.Watched{{Of: "engine", PID: p.PID}}, out...)
		case p.Fleet == fleet:
			out = append(out, perf.Watched{Of: "worker", PID: p.PID})
		}
	}
	if len(out) != 2 || out[0].Of != "engine" {
		t.Fatalf("the Engine's processes: %+v, want the Engine and %s's worker", own.Processes, fleet)
	}
	return out
}
