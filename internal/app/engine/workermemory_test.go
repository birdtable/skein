package engine

import (
	"math"
	"testing"
)

// A worker holds its Go memory to WorkerMemory, so the collector hands back
// what a first read took, unless GOMEMLIMIT already set a limit, which it
// keeps.
//
// What it costs when this fails: a worker keeps the peak of its first read,
// hundreds of MB, for its life, or overrides a person's own GOMEMLIMIT.
func TestAWorkerHoldsItsMemoryToALimitUnlessOneIsSet(t *testing.T) {
	t.Parallel()
	if got := memoryLimit(math.MaxInt64); got != WorkerMemory {
		t.Errorf("with no limit set a worker takes %d, want %d", got, WorkerMemory)
	}
	if got := memoryLimit(1 << 30); got != 1<<30 {
		t.Errorf("with GOMEMLIMIT at 1 GiB a worker takes %d, want it kept", got)
	}
}
