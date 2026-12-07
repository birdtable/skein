package engine

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Stop hands a running Engine the machine's stop Command for the fleets the
// person was shown, and waits up to wait for it to say what it did and then
// for its socket to take no more calls. The answer carries each refusal and
// the code a refused stop ends on.
func Stop(ctx context.Context, door spec.EngineDoor, shown []spec.EngineFleet, wait time.Duration) (spec.EngineApplied, error) {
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
	for by := time.Now().Add(wait); ; time.Sleep(100 * time.Millisecond) {
		switch err := door.Up(ctx); {
		case errors.Is(err, spec.ErrEngineDown):
			return a, nil
		case time.Now().After(by):
			return a, fmt.Errorf("the Engine still answers %s after it took the stop", wait)
		}
	}
}
