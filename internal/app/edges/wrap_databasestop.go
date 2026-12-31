package edges

import "context"

// WrapDatabaseStop returns a stop of skein-database that calls stop through
// r, one edge event per stop, its op "stop" and its
// target the state folder, and l, the stop's row, which cmd/skein's wiring
// names, registered in Linked; it is an error only where Register refuses l.
// It holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapDatabaseStop(stop func(ctx context.Context, state string) (int, error), r *Recorder, l Link) (func(ctx context.Context, state string) (int, error), error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return func(ctx context.Context, state string) (pid int, err error) {
		err = r.Call(l.Adapter, "stop", state, func() (Sent, error) {
			var e error
			pid, e = stop(ctx, state)
			return Sent{}, e
		})
		return pid, err
	}, nil
}
