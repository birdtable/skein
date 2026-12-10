package engine

// A worker's Go memory is held to a limit, so the collector hands back what
// a first read of every transcript took, which it otherwise keeps for its
// life.

import (
	"math"
	"runtime/debug"
)

// WorkerMemory is the soft limit a worker's Go memory is held to, where
// GOMEMLIMIT sets none: the collector works to it, and hands back what a
// first read of every transcript took. Its live heap after that read is
// tens of MB.
const WorkerMemory = 256 << 20

// HoldWorkerMemory sets the limit a worker runs under: GOMEMLIMIT's where
// it set one, else WorkerMemory.
func HoldWorkerMemory() { debug.SetMemoryLimit(memoryLimit(debug.SetMemoryLimit(-1))) }

// memoryLimit is the limit a worker sets, given the one the runtime has.
func memoryLimit(set int64) int64 {
	if set != math.MaxInt64 {
		return set
	}
	return WorkerMemory
}
