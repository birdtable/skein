package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapDatabaseStep returns a step of the databases that calls step through r,
// one edge event per call, its op "step" and its target the program, and l,
// the step's row, which cmd/skein's wiring names, registered in Linked; it is
// an error only where Register refuses l. It holds no state of its own and
// changes no argument and no result (7.7 rule 10).
func WrapDatabaseStep(step func(ctx context.Context, state, program string, names []string, back string) ([]spec.BrokenDatabase, error), r *Recorder, l Link) (func(ctx context.Context, state, program string, names []string, back string) ([]spec.BrokenDatabase, error), error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return func(ctx context.Context, state, program string, names []string, back string) (broken []spec.BrokenDatabase, err error) {
		err = r.Call(l.Adapter, "step", program, func() (Sent, error) {
			var e error
			broken, e = step(ctx, state, program, names, back)
			return Sent{}, e
		})
		return broken, err
	}, nil
}
