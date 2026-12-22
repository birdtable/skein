package proc

import (
	"context"
	"errors"
	"fmt"
	"sync"

	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// exitWatch is the spec.ExitWatch slot, on go-proc's watcher, which holds a
// process by its start as the system counts it; a record's text is matched
// to that here (StartMatches).
type exitWatch struct {
	w       exitWatcher
	startOf func(pid int) (goproc.Born, error)
	out     chan spec.ProcExit

	mu sync.Mutex
	// held is each process watched, as Watch was given it, by the start
	// go-proc holds it by: a pid given again is another of them.
	held map[spec.ProcExit]goproc.Born
}

var _ spec.ExitWatch = (*exitWatch)(nil)

// exitWatcher is what exitWatch asks of go-proc's watcher, which a test
// stands in for.
type exitWatcher interface {
	AddBorn(pid int, born goproc.Born) error
	Exits() <-chan goproc.Exit
	Err() error
}

// WatchExits is a watch of no process yet, until ctx ends. A system that
// gives no notice of a process's end is refused with an error that wraps
// errors.ErrUnsupported.
func WatchExits(ctx context.Context) (spec.ExitWatch, error) {
	w, err := goproc.WatchExits(ctx)
	if err != nil {
		return nil, fmt.Errorf("watching for a process's end: %w", err)
	}
	return passing(ctx, w, goproc.StartOf), nil
}

// passing is the watch on w, handing on its exits until ctx ends.
func passing(ctx context.Context, w exitWatcher, startOf func(int) (goproc.Born, error)) *exitWatch {
	x := &exitWatch{w: w, startOf: startOf, out: make(chan spec.ProcExit), held: map[spec.ProcExit]goproc.Born{}}
	step.Go(ctx, func() { x.pass(ctx) })
	return x
}

// Err is spec.ExitWatch's.
func (x *exitWatch) Err() error { return x.w.Err() }

// Exits is the notices, one a process.
func (x *exitWatch) Exits() <-chan spec.ProcExit { return x.out }

// Watch is spec.ExitWatch's.
func (x *exitWatch) Watch(pid int, start string) (bool, error) {
	if start == "" {
		return false, fmt.Errorf("process %d has no recorded start, so its end can't be told from another's", pid)
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	is := spec.ProcExit{PID: pid, Start: start}
	if _, ok := x.held[is]; ok {
		return true, nil
	}
	born, err := x.startOf(pid)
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
	x.held[is] = born
	return true, nil
}

// pass hands on each end the watcher tells of until it ends. One that ended
// between the read of its start and the watch is an end like any other,
// whatever the watcher could say of when.
func (x *exitWatch) pass(ctx context.Context) {
	defer close(x.out)
	for e := range x.w.Exits() {
		is, ok := x.let(e)
		if !ok {
			continue
		}
		select {
		case x.out <- is:
		case <-ctx.Done():
			return
		}
	}
}

// let is the process e ended, held no longer.
func (x *exitWatch) let(e goproc.Exit) (spec.ProcExit, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for is, born := range x.held {
		if is.PID == e.PID && born.Equal(e.Born) {
			delete(x.held, is)
			return is, true
		}
	}
	return spec.ProcExit{}, false
}
