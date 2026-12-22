package plan

import (
	"context"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/step"
)

// WaitFor tries until try admits, a trigger or the floor runs it again,
// and gives up at deadline, as now reads the time: run --wait (D28, 5). It
// returns the last reason try gave and whether the wait expired. The floor
// is a real timer, so a test runs it in a synctest bubble.
func WaitFor(ctx context.Context, now func() time.Time, deadline time.Time, floor time.Duration, triggers []Trigger,
	try func(ctx context.Context) (done bool, reason string, err error)) (string, bool, error) {
	ch := make(chan Event, 16)
	tctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() {
		cancel()
		wg.Wait()
	}()
	for _, t := range triggers {
		wg.Go(func() { _ = step.Guard(ctx, func() error { t(tctx, ch); return nil })() }) //nolint:errcheck // a panic has ended the step, which says it
	}
	if floor <= 0 {
		floor = Floor
	}
	for {
		done, reason, err := try(ctx)
		if done || err != nil {
			return reason, false, err
		}
		left := deadline.Sub(now())
		if left <= 0 {
			return reason, true, nil
		}
		select {
		case <-ctx.Done():
			return reason, false, ctx.Err()
		case <-ch:
		case <-time.After(min(floor, left)):
		}
	}
}
