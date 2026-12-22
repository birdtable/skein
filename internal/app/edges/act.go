package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/step"
)

// act is a call that writes outside skein, or launches, closes or types,
// made through record as an act of ctx's step: refused, with nothing called
// and no edge event, once the step was left or lost a goroutine to a panic
// (step.Act). fn is given the act's context, so what the adapter writes
// under it is part of it. Every write method of a wrapper goes through it:
// TestNoWrittenEdgeActsForAStepThatWasLeft calls each.
func act(ctx context.Context, record func(fn func() (Sent, error)) error, fn func(context.Context) (Sent, error)) error {
	return step.Act(ctx, func(ctx context.Context) error {
		return record(func() (Sent, error) { return fn(ctx) })
	})
}
