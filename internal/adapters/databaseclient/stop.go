package databaseclient

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// noteWait is how long a holder of the lock whose note names no process yet
// is waited for: it writes the note right after it takes the lock.
const noteWait = 5 * time.Second

// Held is whether a skein-database holds the lock in state, skein's state
// folder, and its process, 0 where its note names none yet. It asks the
// program nothing, so it does not keep it from its rest.
func Held(state string) (pid int, held bool, err error) {
	h, err := Starter{State: state}.holder()
	return h.pid, h.held, err
}

// Stop ends the skein-database that holds the lock in state, with end, which
// is given the process and the start its note names, and answers the process
// it ended, 0 where none ran. One another command started meanwhile is ended
// too, up to tries of them.
func Stop(ctx context.Context, state string, end func(pid int, start string) error) (int, error) {
	s := Starter{State: state}
	last, ends := 0, 0
	for unnamed := time.Duration(0); ; {
		h, err := s.holder()
		switch {
		case err != nil:
			return last, err
		case !h.held:
			return last, nil
		case h.pid == 0 && unnamed >= noteWait:
			return last, errors.New("skein-database's lock is held, and its note names no process to end")
		case h.pid == 0:
			unnamed += poll
			select {
			case <-ctx.Done():
				return last, ctx.Err()
			case <-time.After(poll):
			}
			continue
		case ends == tries:
			return last, fmt.Errorf("skein-database's lock is held again, by process %d, after %d were ended: something starts it", h.pid, ends)
		}
		if err := end(h.pid, h.start); err != nil {
			return last, fmt.Errorf("%s, process %d: %w", spec.DatabaseProgram, h.pid, err)
		}
		last, ends = h.pid, ends+1
	}
}
