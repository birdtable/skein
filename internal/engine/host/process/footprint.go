package process

// What each database the Engine holds open takes, and the Engine's own
// memory and processes, as the engine-run answer says them (ownrun.go).

import (
	"context"
	"runtime"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// footprints is each database the engine holds open, the machine's first and
// then each owned fleet's by name, read now; none without an Upkeep.
func (f *Fleets) footprints(ctx context.Context) []spec.EngineDatabase {
	if f.upkeep == nil {
		return []spec.EngineDatabase{}
	}
	return f.upkeep.Footprints(ctx, f)
}

// goMemory is this process's Go memory now. ReadMemStats stops the world
// for a moment, once an ask: the engine-run read is a person's, not a
// hook's.
func goMemory() spec.EngineGoMemory {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	bytes := func(n uint64) int64 { return int64(n) } //nolint:gosec // a process's memory is far below 2^63
	idle, returned, goal, highest := bytes(ms.HeapIdle), bytes(ms.HeapReleased), bytes(ms.NextGC), bytes(ms.HeapSys)
	return spec.EngineGoMemory{HeapInuse: bytes(ms.HeapInuse), Sys: bytes(ms.Sys),
		HeapIdle: &idle, HeapReturned: &returned, GCGoal: &goal, HeapHighest: &highest}
}

// processes is the Engine and each process it started, as Config.Processes
// reads them, with the Engine's own Go memory in its row. None read is an
// empty list, never a missing key.
func (f *Fleets) processes() []spec.EngineProcess {
	if f.procs == nil {
		return []spec.EngineProcess{}
	}
	out := f.procs()
	g := goMemory()
	for i := range out {
		if out[i].Role == spec.ProcessEngine {
			out[i].GoHeapInuse, out[i].GoSys = &g.HeapInuse, &g.Sys
		}
	}
	if out == nil {
		out = []spec.EngineProcess{}
	}
	return out
}
