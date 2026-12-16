package engine

import (
	"context"
	"math"
	"runtime/debug"
	"testing"
)

// A worker starts under WorkerMemory, unless GOMEMLIMIT already set a
// limit, which it keeps.
//
// What it costs when this fails: a worker keeps the peak of its first read,
// hundreds of MB, until its first reading of its live heap, or overrides a
// person's own GOMEMLIMIT.
func TestAWorkerHoldsItsMemoryToALimitUnlessOneIsSet(t *testing.T) {
	t.Parallel()
	if got := memoryLimit(math.MaxInt64); got != WorkerMemory {
		t.Errorf("with no limit set a worker takes %d, want %d", got, WorkerMemory)
	}
	if got := memoryLimit(1 << 30); got != 1<<30 {
		t.Errorf("with GOMEMLIMIT at 1 GiB a worker takes %d, want it kept", got)
	}
}

// A worker's soft limit follows its live heap, at least twice above it and
// never below WorkerMemory; [engine] worker_memory's size holds it there
// whatever the heap, and off sets none.
//
// What it costs when this fails: a large fleet's worker, its live heap 70
// to 200 MB, runs against a 256 MiB limit while a round allocates GBs, and
// its collector takes one to two cores without end; or a small fleet's
// worker never hands back its first read.
func TestAWorkersLimitSitsWellAboveItsLiveHeap(t *testing.T) {
	t.Parallel()
	for _, live := range []int64{0, 25 << 20, 70 << 20, 100 << 20, 163 << 20, 203 << 20, 2 << 30} {
		got := workerLimit(MemoryHold{}, live)
		if got < 2*live || got < WorkerMemory {
			t.Errorf("a live heap of %d MiB is held to %d MiB, want at least %d MiB", live>>20, got>>20, max(2*live, WorkerMemory)>>20)
		}
	}
	if got := workerLimit(MemoryHold{}, 10<<20); got != WorkerMemory {
		t.Errorf("a small fleet's worker, 10 MiB live, is held to %d MiB, want %d", got>>20, WorkerMemory>>20)
	}
	if got := workerLimit(MemoryHold{}, math.MaxInt64/2); got != math.MaxInt64 {
		t.Errorf("a live heap past what four times holds is held to %d, want no limit", got)
	}
	if got := workerLimit(MemoryHold{Limit: 1 << 30}, 900<<20); got != 1<<30 {
		t.Errorf("worker_memory = 1G is held to %d, want 1 GiB whatever the heap", got)
	}
	if got := workerLimit(MemoryHold{Off: true}, 900<<20); got != math.MaxInt64 {
		t.Errorf("worker_memory = off is held to %d, want no limit", got)
	}
}

// FollowWorkerMemory sets the runtime's limit and collector percent from
// [engine], and keeps those GOMEMLIMIT and GOGC set.
//
// What it costs when this fails: machine.toml's keys are read and change
// nothing, or a person's own GOMEMLIMIT or GOGC is overridden.
func TestAWorkerHoldsWhatMachineTomlSaysUnlessTheEnvironmentSetsIt(t *testing.T) { //nolint:paralleltest // serial: it sets the process's own memory limit and collector percent
	limit, gc := debug.SetMemoryLimit(-1), debug.SetGCPercent(-1)
	debug.SetGCPercent(gc)
	t.Cleanup(func() { debug.SetMemoryLimit(limit); debug.SetGCPercent(gc) })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	FollowWorkerMemory(ctx, MemoryHold{Limit: 1 << 30, GCPercent: 150})
	if got := debug.SetMemoryLimit(-1); got != 1<<30 {
		t.Errorf("worker_memory = 1G set %d", got)
	}
	if got := debug.SetGCPercent(150); got != 150 {
		t.Errorf("worker_gc = 150 set %d", got)
	}

	debug.SetMemoryLimit(3 << 30)
	debug.SetGCPercent(80)
	FollowWorkerMemory(ctx, MemoryHold{Limit: 1 << 30, GCPercent: 150, LimitSet: true, GCSet: true})
	if got := debug.SetMemoryLimit(-1); got != 3<<30 {
		t.Errorf("with GOMEMLIMIT set the limit is %d, want the environment's 3 GiB", got)
	}
	if got := debug.SetGCPercent(80); got != 80 {
		t.Errorf("with GOGC set the percent is %d, want the environment's 80", got)
	}

	FollowWorkerMemory(ctx, MemoryHold{Off: true})
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 {
		t.Errorf("worker_memory = off left a limit of %d", got)
	}

	FollowWorkerMemory(ctx, MemoryHold{})
	if got := debug.SetMemoryLimit(-1); got < WorkerMemory || got < WorkerMemoryTimes*liveHeap()/2 {
		t.Errorf("following the live heap (%d) set %d", liveHeap(), got)
	}
}
