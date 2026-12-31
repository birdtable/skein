package databaseclient

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// noteWait is how long a lock is waited for whose note names no process, or
// the one just ended: a holder writes its note right after it takes the lock,
// and the lock of a process that ended may be free a moment after it is gone.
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
	var gone holder // the one ended last, which is not ended, nor counted, again
	for unnamed := time.Duration(0); ; {
		h, err := s.holder()
		switch {
		case err != nil:
			return last, err
		case !h.held:
			return last, nil
		case h.pid == 0 && unnamed >= noteWait:
			return last, errors.New("skein-database's lock is held, and its note names no process to end")
		case h.is(gone) && unnamed >= noteWait:
			return last, fmt.Errorf("skein-database's lock is still held, and its note names process %d, which has ended", h.pid)
		case h.pid == 0, h.is(gone):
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
		last, ends, gone, unnamed = h.pid, ends+1, h, 0
	}
}

// is is whether h's note names the process o's does, 0 being none.
func (h holder) is(o holder) bool { return h.pid != 0 && h.pid == o.pid && h.start == o.start }
