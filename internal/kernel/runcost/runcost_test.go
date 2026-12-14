package runcost

import (
	"errors"
	"testing"
	"time"
)

var sink []byte //nolint:gochecknoglobals // a test's allocation, kept from the compiler

// What was spent between two readings is their difference: the CPU time
// the reader gave, and at least what was allocated between them. A CPU time
// unread at either end is unread, never 0.
//
// What it costs when this fails: a round's cost is the process's whole life,
// or a CPU time not read reads as none spent.
func TestWhatWasSpentBetweenTwoReadingsIsTheirDifference(t *testing.T) {
	t.Parallel()
	cpu := 3 * time.Second
	reader := func() (time.Duration, error) { return cpu, nil }
	was := Read(reader)
	sink = make([]byte, 1<<20)
	cpu += 40 * time.Millisecond
	got := Read(reader).Since(was)
	if got.CPUErr != nil || got.CPU != 40*time.Millisecond {
		t.Errorf("cpu %v (%v), want 40ms read", got.CPU, got.CPUErr)
	}
	if got.AllocBytes < 1<<20 || got.GCCPU < 0 || got.CgoCalls < 0 {
		t.Errorf("allocated %d, collector %v, cgo calls %d", got.AllocBytes, got.GCCPU, got.CgoCalls)
	}
	if got := Read(nil).Since(was); !errors.Is(got.CPUErr, ErrNoCPU) || got.CPU != 0 {
		t.Errorf("no reader: cpu %v (%v), want unread", got.CPU, got.CPUErr)
	}
	failed := errors.New("refused")
	if got := Read(reader).Since(Read(func() (time.Duration, error) { return 0, failed })); !errors.Is(got.CPUErr, failed) || got.CPU != 0 {
		t.Errorf("a failed start: cpu %v (%v), want unread", got.CPU, got.CPUErr)
	}
}
