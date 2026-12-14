package process

import (
	"errors"
	"testing"
	"time"
)

// The Engine's own cost is its CPU time, as its reader gives it, what its
// heap was given and its calls into C; a CPU time not read is unread, never
// 0 (R5).
//
// What it costs when this fails: skein engine says nothing of what the
// Engine process spends, or says it spent nothing where it was not read.
func TestTheEnginesOwnCostIsReadAndACPUNotReadIsUnread(t *testing.T) {
	t.Parallel()
	got := ownCost(func() (time.Duration, error) { return 1500 * time.Millisecond, nil })
	if got.CPUMS == nil || *got.CPUMS != 1500 || len(got.Unread) != 0 {
		t.Errorf("cpu %v, unread %v; want 1500 ms read", got.CPUMS, got.Unread)
	}
	if got.AllocBytes <= 0 || got.CgoCalls < 0 || got.GCCPUMS < 0 {
		t.Errorf("allocated %d, cgo calls %d, collector %v ms", got.AllocBytes, got.CgoCalls, got.GCCPUMS)
	}
	for name, cpu := range map[string]func() (time.Duration, error){
		"no reader":       nil,
		"a reader failed": func() (time.Duration, error) { return 0, errors.New("refused") },
	} {
		if got := ownCost(cpu); got.CPUMS != nil || len(got.Unread) != 1 {
			t.Errorf("%s: cpu %v, unread %v; want none read and why", name, got.CPUMS, got.Unread)
		}
	}
}
