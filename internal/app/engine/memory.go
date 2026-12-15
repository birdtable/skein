package engine

// A process of the Engine's own tells the Engine its Go memory, which no
// other process can read of it, so skein engine can say it beside the
// process's footprint. A failure is not said: it is a reading, and the next
// one tries again (R9).

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// MemoryEvery is how often a process tells its memory.
const MemoryEvery = 15 * time.Second

// TellMemory tells through tell this process's Go memory now and each
// MemoryEvery until ctx ends, with the fleet it runs the rounds of and the
// last rounds and commands served rounds keeps; it returns
// at once. A process that tells its memory is the Engine's worker, so its Go
// memory is held to its limit too (HoldWorkerMemory).
func TellMemory(ctx context.Context, tell func(context.Context, spec.EngineWorkerMemory) error, fleet string, rounds *Rounds) {
	HoldWorkerMemory()
	go func() {
		t := time.NewTicker(MemoryEvery)
		defer t.Stop()
		for {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			_ = tell(ctx, spec.EngineWorkerMemory{PID: os.Getpid(), Fleet: fleet, GoHeapInuse: int64(ms.HeapInuse), GoSys: int64(ms.Sys), Rounds: rounds.Last(), Served: rounds.Served()}) //nolint:errcheck,gosec // a reading that is not sent is tried again; a process's memory is far below 2^63
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
