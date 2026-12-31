package edges

import "context"

// WrapDatabaseStart returns a start of skein-database that calls start
// through r, one edge event per call, its op "start" and its target the
// program, and l, the start's row, which cmd/skein's wiring names, registered
// in Linked; it is an error only where Register refuses l. It holds no state
// of its own and changes no argument and no result (7.7 rule 10).
func WrapDatabaseStart(start func(ctx context.Context, state, program string) error, r *Recorder, l Link) (func(ctx context.Context, state, program string) error, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return func(ctx context.Context, state, program string) error {
		return r.Call(l.Adapter, "start", program, func() (Sent, error) { return Sent{}, start(ctx, state, program) })
	}, nil
}
