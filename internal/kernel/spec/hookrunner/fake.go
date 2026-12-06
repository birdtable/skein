package hookrunner

import (
	"context"
	"fmt"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Call is one run the fake was asked for.
type Call struct {
	Hook  Hook
	Event spec.Event
}

// Fake is a Runner that runs nothing: it returns the result scripted for a
// hook's name, and records each call, for the guards' tests. A hook with no
// script is an error, never a pass. With Hold set, a run waits until its
// context ends, as a program that does not finish would.
type Fake struct {
	Script map[string]Result
	Hold   bool

	mu    sync.Mutex
	calls []Call
}

// Run is the scripted result for h, or ctx's error once it ends.
func (f *Fake) Run(ctx context.Context, h Hook, e spec.Event) Result {
	f.mu.Lock()
	f.calls = append(f.calls, Call{Hook: h, Event: e})
	f.mu.Unlock()
	if len(h.Argv) == 0 {
		return Result{Exit: -1, Err: ErrNoProgram}
	}
	if f.Hold {
		<-ctx.Done()
	}
	if err := ctx.Err(); err != nil {
		return Result{Exit: -1, Err: err}
	}
	r, ok := f.Script[h.Name]
	if !ok {
		return Result{Exit: -1, Err: fmt.Errorf("the fake has no script for hook %q", h.Name)}
	}
	return r
}

// Calls are the runs asked for, in order.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Call(nil), f.calls...)
}
