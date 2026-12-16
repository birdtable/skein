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

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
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
	watched, client := quietFleet(t)
	ctx, cancel := context.WithTimeout(t.Context(), window+idleWait+time.Minute)
	defer cancel()
	rest, err := perf.SampleMemory(perf.SilentMemory, watched, perf.ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	figs, err := perf.SampleQuiet(ctx, watched, window, perf.ReadProcess)
	if err != nil {
		t.Fatal(err)
	}
	idle, err := idleMemory(ctx, t, client, watched)
	if err != nil {
		t.Fatal(err)
	}
	figs = append(figs, append(rest, idle...)...)
	t.Log("\n" + perf.SilentTable(fmt.Sprintf("%d agents at their prompt, a window of %s", silentAgents, window), figs, limits))
	if !scale {
		t.Log("silent budget   limits not held: a minute's window prints them, and SKEIN_BUDGET_SCALE=1 holds them over ten")
		return
	}
	for _, broken := range perf.CheckSilent(figs, limits) {
		t.Error(broken)
	}
}

// quietFleet is the silent run's machine: the Engine up, the fleet's
// silentAgents agents started and at their prompt, the Engine owning the
// fleet, and a round ended after its first, a cold start's, which the
// window leaves out. It is the Engine and the fleet's worker, as the sampler
// watches them.
func quietFleet(t *testing.T) ([]perf.Watched, engineclient.Client) {
	t.Helper()
	dir, env, run := unkeptFleetMachine(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	defer cancel()
	env["XDG_STATE_HOME"] = testkit.ShortDir(t) // the Engine's socket is in the state folder, held to a socket path's length
	engine, client := engineUp(ctx, t, installedEngine(t, nil), dir, env)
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
	cold := workerRounds(ctx, t, client, time.Time{})
	_ = workerRounds(ctx, t, client, cold[len(cold)-1].At)
	return engineAndWorker(ctx, t, client, "tidy"), client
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
