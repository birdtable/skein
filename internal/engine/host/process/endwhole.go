package process

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/engine/host/worker"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// awaited is what Run waits for as it ends, each in a person's words, so an
// end that runs past its limit can say what held it.
type awaited struct {
	mu    sync.Mutex
	names []string
	jobs  sync.WaitGroup
	// leaves keeps how this run ended where a client reads it with the
	// engine down, for an end that never reaches the stop's own record.
	leaves func(ended error)
}

// begins notes that what is waited for, until ended is called.
func (a *awaited) begins(what string) (ended func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.names = append(a.names, what)
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if i := slices.Index(a.names, what); i >= 0 {
			a.names = slices.Delete(a.names, i, i+1)
		}
	}
}

// beside runs job, called what, beside Run, whose end waits for it (wait).
func (a *awaited) beside(what string, job func()) {
	ended := a.begins(what)
	a.jobs.Go(func() {
		defer ended()
		job()
	})
}

// wait waits for every job beside began.
func (a *awaited) wait() { a.jobs.Wait() }

// left names what is still waited for.
func (a *awaited) left() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cmp.Or(strings.Join(a.names, ", "), "its own start")
}

// leavesBy has leaves keep how this run ended, where its end is given up on.
func (a *awaited) leavesBy(leaves func(ended error)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.leaves = leaves
}

// limited bounds the whole end of a run: from ctx's end, or the error the
// door ended on (told), until over is closed, it has c.EndLimit (spec.EngineEndLimit where zero). Past
// it, it says what is still waited for, keeps how the run ended, writes
// every goroutine's stack to c.Log and calls c.Abandon, which ends the
// process with the lock held until it is gone. What was committed is in each
// database's log, which the next open reads.
func (a *awaited) limited(ctx context.Context, c Config, told <-chan error, over <-chan struct{}) {
	var ended error
	select {
	case <-ctx.Done():
	case ended = <-told:
	case <-over:
		return
	}
	limit := cmp.Or(c.EndLimit, spec.EngineEndLimit)
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case <-over:
		return
	case <-t.C:
	}
	said(c.Say)("the engine was told to end %s ago and still waits for: %s; it ends without them, and what was committed is read at its next open", limit, a.left())
	a.mu.Lock()
	leaves := a.leaves
	a.mu.Unlock()
	if leaves != nil {
		leaves(ended)
	}
	if c.Log != nil {
		worker.Stacks(c.Log, fmt.Sprintf("the engine's end ran past %s", limit), "the process ends")
	}
	if c.Abandon != nil {
		c.Abandon()
	}
}
