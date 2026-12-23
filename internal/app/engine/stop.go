package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrStillEnding is an Engine that took the stop, answers no more and holds
// its lock past the wait: no new one can start until its process is gone.
var ErrStillEnding = errors.New("the Engine is still ending")

// Stop hands a running Engine the machine's stop Command for the fleets the
// person was shown, and waits up to wait for it to say what it did and then
// for its socket to take no more calls and its process to give up the lock
// in state, which it holds past its socket: an Engine started before that
// exits. While a fleet's worker is still ending, it waits as much longer as
// the Engine gives that worker, and past a second tells workers.Waiting each
// time the fleets waited for change. The answer carries each refusal
// and the code a refused stop ends on.
func Stop(ctx context.Context, door spec.EngineDoor, shown []spec.EngineFleet, state string, wait time.Duration, workers Workers) (spec.EngineApplied, error) {
	q, err := door.Apply(ctx, spec.EngineCommand{Command: spec.EngineCommandStop, Plan: spec.EngineMachinePlan(shown)})
	if err != nil {
		return spec.EngineApplied{}, fmt.Errorf("the Engine did not take the stop: %w", err)
	}
	a, done, err := door.Applied(ctx, q.ID, wait)
	switch {
	case err != nil:
		return a, fmt.Errorf("the Engine took the stop and did not say what it did: %w", err)
	case !done:
		return a, fmt.Errorf("the Engine took the stop and did not say what it did within %s", wait)
	case a.Code != 0:
		return a, nil
	}
	path := filepath.Join(state, spec.EngineLockName)
	var waited []string
	most := wait
	for began := time.Now(); ; time.Sleep(100 * time.Millisecond) {
		down := errors.Is(door.Up(ctx), spec.ErrEngineDown)
		h, held := lock.Held{}, false
		if down {
			if h, held, err = lock.Probe(path, path+".note"); err != nil {
				return a, fmt.Errorf("the Engine answers no more, and whether its process ended can't be read: %w", err)
			}
		}
		if down && !held {
			return a, nil
		}
		s, _, _ := workers.Left() //nolint:errcheck // a record that can't be read adds no wait
		if len(s.Ending) > 0 {
			most = max(most, wait+s.Within)
			if time.Since(began) > time.Second && !slices.Equal(s.Ending, waited) {
				waited = s.Ending
				workers.Waiting(s.Ending, s.Within)
			}
		}
		switch {
		case time.Since(began) <= most:
		case down && len(s.Ending) > 0:
			return a, fmt.Errorf("%w: it took the stop and is still ending %s after %s: process %d holds its lock %s", ErrStillEnding, WorkersOf(s.Ending), most, h.By, path)
		case down:
			return a, fmt.Errorf("%w: process %d still holds its lock %s, %s after it took the stop", ErrStillEnding, h.By, path, most)
		default:
			return a, fmt.Errorf("the Engine still answers %s after it took the stop", most)
		}
	}
}

// Workers is how a stop follows the workers it waits for: Left reads how the
// Engine's last run ended, or is ending, as spec.EngineTraces' LastStop does,
// and Waiting is told whose workers it waits for and how long each has.
type Workers struct {
	Left    func() (spec.EngineStop, bool, error)
	Waiting func(fleets []string, within time.Duration)
}

// WorkersOf names the workers of fleets: "acme's worker", "acme's and
// tidy's workers".
func WorkersOf(fleets []string) string {
	if len(fleets) == 1 {
		return fleets[0] + "'s loop"
	}
	return strings.Join(fleets[:len(fleets)-1], "'s, ") + "'s and " + fleets[len(fleets)-1] + "'s loops"
}
