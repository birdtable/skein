//go:build cgo

package acceptance

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/perf"
)

// A worker's first round after a restart, on a 42-agent fleet with its
// day of events in the window (a live fleet's size: about 48,000).
// The worker is ended and the Engine runs it again; the allocation
// profile it writes as its first round ends is kept in the folder named
// by SKEIN_BUDGET_PROFILES, to read with go tool pprof, and the round's
// allocation is logged beside a settled round's.
//
// It runs only with SKEIN_BENCH=1 and SKEIN_BUDGET_PROFILES set.
//
// What it costs when this fails: a restart of the Engine reads the whole
// history again in each of a machine's workers, and with the worker's
// memory limit that is minutes of collection.
func TestAWorkersFirstRoundAfterARestart(t *testing.T) {
	t.Parallel()
	keep := os.Getenv("SKEIN_BUDGET_PROFILES")
	if os.Getenv("SKEIN_BENCH") != "1" || keep == "" {
		t.Log("restart run   not run: it needs SKEIN_BENCH=1 and SKEIN_BUDGET_PROFILES, a folder for the profiles")
		return
	}
	cache := os.Getenv("SKEIN_BUDGET_FIXTURES")
	if cache == "" {
		cache = isolate.TempDir(t)
	}
	s := perf.FleetDB{Agents: 42, Days: 3, Events: 30, Ledger: 40, PayloadEvery: 10, PayloadBytes: 2 << 10, Recent: 47858 / 42, Seed: 1}
	ctx, client, _, _, _ := budgetFleet(t, cache, s, filepath.Join(keep, "live"))
	first := workerRounds(ctx, t, client, time.Time{})
	t.Logf("first start   first round alloc %d, wall %.0f ms", first[0].AllocBytes, first[0].WallMS)
	mark := first[len(first)-1].At
	settled := roundsAtLeast(ctx, t, client, mark, 3)
	for _, r := range settled {
		t.Logf("settled       round alloc %d, wall %.0f ms", r.AllocBytes, r.WallMS)
	}
	pid := workerPID(ctx, t, client)
	gone := settled[len(settled)-1].At // the old worker's last round; the new worker's are after it
	worker, err := os.FindProcess(pid)
	if err != nil {
		t.Fatalf("the worker %d: %v", pid, err)
	}
	if err := worker.Signal(os.Interrupt); err != nil {
		t.Fatalf("ending the worker %d: %v", pid, err)
	}
	for {
		p, rounds := workerAfter(ctx, t, client, pid, gone)
		if len(rounds) >= 4 {
			for i, r := range rounds {
				t.Logf("restarted     worker %d, round %d: alloc %d, wall %.0f ms, asks %d, lines %d", p, i+1, r.AllocBytes, r.WallMS, r.LedgerAsks, r.LedgerLines)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the restarted worker told no 4 rounds: %v", ctx.Err())
		case <-time.After(time.Second):
		}
	}
	entries, _ := filepath.Glob(filepath.Join(keep, "live", "allocs-*.pprof"))
	t.Logf("profiles      %v", entries)
}

// workerPID is the pid of the fleet's worker.
func workerPID(ctx context.Context, t *testing.T, client engineclient.Client) int {
	t.Helper()
	own, err := client.OwnRun(ctx)
	if err != nil {
		t.Fatalf("the Engine's own run: %v", err)
	}
	for _, p := range own.Processes {
		if p.Fleet == perf.Project {
			return p.PID
		}
	}
	t.Fatal("the Engine tells no worker for the fleet")
	return 0
}

// workerAfter is the fleet's worker if its pid is not old, and its rounds
// ended after since.
func workerAfter(ctx context.Context, t *testing.T, client engineclient.Client, old int, since time.Time) (int, []spec.EngineRound) {
	t.Helper()
	own, err := client.OwnRun(ctx)
	if err != nil {
		t.Fatalf("the Engine's own run: %v", err)
	}
	for _, p := range own.Processes {
		if p.Fleet != perf.Project || p.PID == old {
			continue
		}
		var out []spec.EngineRound
		for _, r := range p.Rounds {
			if r.At.After(since) {
				out = append(out, r)
			}
		}
		return p.PID, out
	}
	return 0, nil
}

// roundsAtLeast is the worker's rounds after since, once n of them are told.
func roundsAtLeast(ctx context.Context, t *testing.T, client engineclient.Client, since time.Time, n int) []spec.EngineRound {
	t.Helper()
	for {
		if got := workerRounds(ctx, t, client, since); len(got) >= n {
			return got
		}
		select {
		case <-ctx.Done():
			t.Fatalf("the worker told no %d rounds after %s: %v", n, since.Format(time.RFC3339), ctx.Err())
		case <-time.After(time.Second):
		}
	}
}
