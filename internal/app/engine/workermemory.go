package engine

// A worker's Go memory is held to a soft limit, so the collector hands back
// what a first read of every transcript took, which it otherwise keeps for
// its life. The limit follows the live heap, kept WorkerMemoryTimes above
// it: a soft limit near the live heap is no saving but a cost, the
// collector running without end against it while a round allocates.

import (
	"context"
	"math"
	"runtime/debug"
	"runtime/metrics"
	"time"
)

// WorkerMemory is the least soft limit a worker's Go memory is held to,
// and its limit before its first collection, where GOMEMLIMIT and [engine]
// worker_memory set none.
const WorkerMemory = 256 << 20

// WorkerMemoryTimes is how far above its live heap a worker's soft limit
// sits where it follows it. GOGC's own 100 collects at twice the live heap,
// so at four times the collector paces by GOGC, and the limit stops only a
// heap whose live part doubled since it was read.
const WorkerMemoryTimes = 4

// MemoryHold is what a worker holds its Go memory to: [engine]
// worker_memory and worker_gc, and whether GOMEMLIMIT and GOGC already set
// the runtime's own, which it keeps.
type MemoryHold struct {
	// Limit is a fixed soft limit; 0 follows the live heap.
	Limit int64
	// Off sets no soft limit.
	Off bool
	// GCPercent is the collector's GOGC percent; 0 keeps the runtime's.
	GCPercent int
	// LimitSet and GCSet are GOMEMLIMIT and GOGC in the environment.
	LimitSet, GCSet bool
}

// HoldWorkerMemory sets the limit a worker starts under: GOMEMLIMIT's where
// it set one, else WorkerMemory, until FollowWorkerMemory holds its own.
func HoldWorkerMemory() { debug.SetMemoryLimit(memoryLimit(debug.SetMemoryLimit(-1))) }

// memoryLimit is the limit a worker starts under, given the one the
// runtime has.
func memoryLimit(set int64) int64 {
	if set != math.MaxInt64 {
		return set
	}
	return WorkerMemory
}

// FollowWorkerMemory holds this process's Go memory to h now and, where
// its limit follows the live heap, again each MemoryEvery until ctx ends;
// it returns at once.
func FollowWorkerMemory(ctx context.Context, h MemoryHold) {
	if !h.GCSet && h.GCPercent > 0 {
		debug.SetGCPercent(h.GCPercent)
	}
	if h.LimitSet {
		return
	}
	debug.SetMemoryLimit(workerLimit(h, liveHeap()))
	if h.Off || h.Limit > 0 {
		return
	}
	go func() {
		t := time.NewTicker(MemoryEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				debug.SetMemoryLimit(workerLimit(h, liveHeap()))
			}
		}
	}()
}

// workerLimit is the soft limit h holds a worker to whose live heap is
// live bytes, math.MaxInt64 for none.
func workerLimit(h MemoryHold, live int64) int64 {
	switch {
	case h.Off:
		return math.MaxInt64
	case h.Limit > 0:
		return h.Limit
	case live > math.MaxInt64/WorkerMemoryTimes:
		return math.MaxInt64
	}
	return max(WorkerMemory, WorkerMemoryTimes*live)
}

// liveHeap is the heap the last collection marked live, 0 before the first
// or where the runtime does not say it.
func liveHeap() int64 {
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return int64(min(s[0].Value.Uint64(), math.MaxInt64))
}
