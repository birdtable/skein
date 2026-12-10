package cmd

// The Engine's worker tells the Engine its own Go memory, which no other
// process can read of it, so skein engine can say it beside the worker's
// footprint. A failure is not said: it is a reading, and the next one tries
// again (R9).

import (
	"context"
	"os"
	"runtime"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// EngineTellMemory tells the Engine's socket in a state folder a worker's Go
// memory; nil tells none, as in a test that sets none.
var EngineTellMemory func(state string) func(context.Context, spec.EngineWorkerMemory) error //nolint:gochecknoglobals // the binary's wiring, as EngineRows

// memoryEvery is how often a worker tells its memory.
const memoryEvery = 15 * time.Second

// tellMemory tells the Engine this process's Go memory now and each
// memoryEvery until ctx ends.
func tellMemory(ctx context.Context, state string) {
	if EngineTellMemory == nil {
		return
	}
	tell := EngineTellMemory(state)
	go func() {
		t := time.NewTicker(memoryEvery)
		defer t.Stop()
		for {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			_ = tell(ctx, spec.EngineWorkerMemory{PID: os.Getpid(), GoHeapInuse: int64(ms.HeapInuse), GoSys: int64(ms.Sys)}) //nolint:errcheck,gosec // a reading that is not sent is tried again; a process's memory is far below 2^63
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
