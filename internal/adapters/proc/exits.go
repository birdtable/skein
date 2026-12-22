package proc

import (
	"context"
	"errors"
	"fmt"
	"sync"

	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// exitWatch is the spec.ExitWatch slot, on go-proc's watcher, which holds a
// process by its start as the system counts it; a record's text is matched
// to that here (StartMatches).
type exitWatch struct {
	w   *goproc.ExitWatcher
	out chan spec.ProcExit

	mu   sync.Mutex
	held map[int]string // the start each watched pid was given with
}

var _ spec.ExitWatch = (*exitWatch)(nil)

// WatchExits is a watch of no process yet, until ctx ends. A system that
// gives no notice of a process's end is refused with an error that wraps
// errors.ErrUnsupported.
func WatchExits(ctx context.Context) (spec.ExitWatch, error) {
	w, err := goproc.WatchExits(ctx)
	if err != nil {
		return nil, fmt.Errorf("watching for a process's end: %w", err)
	}
	x := &exitWatch{w: w, out: make(chan spec.ProcExit), held: map[int]string{}}
	go x.pass(ctx)
	return x, nil
}

// Exits is the notices, one a process.
func (x *exitWatch) Exits() <-chan spec.ProcExit { return x.out }

// Watch is spec.ExitWatch's.
func (x *exitWatch) Watch(pid int, start string) (bool, error) {
	if start == "" {
		return false, fmt.Errorf("process %d has no recorded start, so its end can't be told from another's", pid)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.held[pid] == start {
		return true, nil
	}
	born, err := goproc.StartOf(pid)
	switch {
	case errors.Is(err, goproc.ErrNoProcess):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("the start of process %d: %w", pid, err)
	case !StartMatches(start, born):
		return false, nil
	}
	if err := x.w.AddBorn(pid, born); err != nil {
		return false, fmt.Errorf("watching process %d: %w", pid, err)
	}
	x.held[pid] = start
	return true, nil
}

// pass hands on each end the watcher tells of until it ends. One that ended
// between the read of its start and the watch is an end like any other,
// whatever the watcher could say of when.
func (x *exitWatch) pass(ctx context.Context) {
	defer close(x.out)
	for e := range x.w.Exits() {
		x.mu.Lock()
		start := x.held[e.PID]
		delete(x.held, e.PID)
		x.mu.Unlock()
		select {
		case x.out <- spec.ProcExit{PID: e.PID, Start: start}:
		case <-ctx.Done():
			return
		}
	}
}
