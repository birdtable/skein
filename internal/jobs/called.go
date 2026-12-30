package jobs

// A run ends with the process that started it: a run whose caller
// is gone has nobody to read how it ends, and holds its slot and its memory
// for nothing. skein job --detach starts one that goes on.

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/birdtable/go-proc/proc"
)

// ErrCallerGone is why a run whose caller ended was ended.
var ErrCallerGone = errors.New("the process that started this run is gone, so the run ends too (--detach starts one that goes on)")

// callerEvery is how often a run looks for its caller.
const callerEvery = time.Second

// WhileCalled is ctx, ended with ErrCallerGone once this process's parent is
// gone, and what stops the watch.
func WhileCalled(ctx context.Context) (context.Context, func()) {
	return whileThere(ctx, callerThere(os.Getppid()))
}

// callerThere is whether parent, this process's, still runs. On Unix a
// process whose parent ends is given another at once; on Windows it keeps
// the number, so the parent's start is read too. A start that can't be read
// ends nothing (R9).
func callerThere(parent int) func() bool {
	start, err := proc.StartOf(parent)
	return func() bool {
		if os.Getppid() != parent {
			return false
		}
		if err != nil {
			return true
		}
		now, err := proc.StartOf(parent)
		if err != nil {
			return !errors.Is(err, proc.ErrNoProcess)
		}
		return now.Equal(start)
	}
}

func whileThere(ctx context.Context, there func() bool) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	go func() {
		t := time.NewTicker(callerEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !there() {
					cancel(ErrCallerGone)
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(nil) }
}
