//go:build cgo

package store

import (
	"context"
	"runtime"
	"testing"
)

// A sweep whose context ends while the writer still runs one of its jobs
// returns without the writer's goroutine writing anything the sweep's
// returns: the job's result is read only once the job reported success.
//
// What it costs when this fails: the engine stopping during a sweep is a
// data race, and the race detector fails whichever test stopped one.
func TestASweepEndedMidJobLeavesNothingForTheWriterToWrite(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	sqlExec(t, w, `INSERT INTO events (id, "at", kind, src) VALUES ('old', ?, 'engine', 'skein')`, old())
	for i := range 300 {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = w.Sweep(ctx, cutoff()) // ended at some step: its error is the point's, not this test's
		}()
		for range i % 40 {
			runtime.Gosched()
		}
		cancel()
		<-done
	}
}
