package process

import (
	"sync/atomic"
	"testing"
)

// The engine says it is up when it starts and again at its stop.
//
// What it costs when this fails: a stopped engine's run in the machine's
// database names the wrong time as when it was last up.
func TestBeatingSaysItAtItsStartAndItsStop(t *testing.T) {
	t.Parallel()
	var calls atomic.Int64
	stop := beating(func() { calls.Add(1) })
	if got := calls.Load(); got != 1 {
		t.Errorf("at its start: %d calls, want 1", got)
	}
	stop()
	if got := calls.Load(); got != 2 {
		t.Errorf("after its stop: %d calls, want 2", got)
	}
}
