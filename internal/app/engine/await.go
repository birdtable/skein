package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// errStartEnded is why a wait ended before its time: the process started
// for it has ended, and no other Engine is up or coming up.
var errStartEnded = errors.New("the Engine's process ended")

// AwaitRun waits, until by, for the Engine a command started as ran to
// answer on door, and no longer than its process runs: one that ended before
// it answered is spec.ErrEngineDown, saying so and where its output is. An
// Engine that finds another's lock in state ends at once, so while the lock
// is held the wait goes on, for that other one; a lock that could not be
// read says nothing, and the wait goes on too.
func AwaitRun(ctx context.Context, door spec.EngineDoor, ran spec.EngineStarted, state string, by time.Time) error {
	waits, end := context.WithCancelCause(ctx)
	defer end(nil)
	step.Go(waits, func() {
		select {
		case <-waits.Done():
		case <-ran.Ended: // never, where nobody watches for it
			path := filepath.Join(state, spec.EngineLockName)
			if _, held, err := lock.Probe(path, path+".note"); err == nil && !held { //nolint:errcheck // the blank is the lock's holder, a type that is an error too; err is read
				end(errStartEnded)
			}
		}
	})
	err := door.Await(waits, by)
	if err != nil && errors.Is(context.Cause(waits), errStartEnded) {
		return fmt.Errorf("%w: process %d ended before the Engine answered; what it printed is in %s", spec.ErrEngineDown, ran.PID, filepath.Join(state, names.Engine, spec.EnginePanicFile))
	}
	return err
}
