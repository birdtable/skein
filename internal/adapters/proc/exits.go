package proc

import (
	"context"
	"errors"

	goproc "github.com/birdtable/go-proc/proc"
)

// Exits is the system's own notice of processes ending, through go-proc's
// watcher: no poll, and nothing runs while no process watched ends.
type Exits struct {
	w   *goproc.ExitWatcher
	out chan int
}

// WatchExits watches no process yet, until ctx ends. A system that gives no
// notice is refused with an error that wraps errors.ErrUnsupported.
func WatchExits(ctx context.Context) (*Exits, error) {
	w, err := goproc.WatchExits(ctx)
	if err != nil {
		return nil, err
	}
	e := &Exits{w: w, out: make(chan int)}
	go func() {
		defer close(e.out)
		for x := range w.Exits() {
			select {
			case e.out <- x.PID:
			case <-ctx.Done():
				return
			}
		}
	}()
	return e, nil
}

// Add watches pid, the process that started at start as a binding writes it
// (FormatStart), and is false where that process has ended already: none has
// the pid, or another process does. A pid it watches already is refused.
func (e *Exits) Add(pid int, start string) (bool, error) {
	b, err := goproc.StartOf(pid)
	switch {
	case errors.Is(err, goproc.ErrNoProcess):
		return false, nil
	case err != nil:
		return false, err
	case !StartMatches(start, b):
		return false, nil
	}
	if err := e.w.AddBorn(pid, b); err != nil {
		return false, err
	}
	return true, nil
}

// Exits gives each pid Add took once, as its process ends. It is closed once
// the watch has ended, and Err then says why.
func (e *Exits) Exits() <-chan int { return e.out }

// Err is why the watch ended, nil while it runs.
func (e *Exits) Err() error { return e.w.Err() }
