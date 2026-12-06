package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapTitles returns a spec.Runner that runs run through r, one edge event
// per run of the launcher's terminal titles, its op the subcommand (argv's
// second word) and its target the program, with the bytes it read, and l,
// the titles' row, which cmd/skein's wiring names,
// registered in Linked; it is an error only where Register refuses l. It
// is the Runner the titles' cache runs, so an answer the cache gives is no
// call and no event. It holds no state of its
// own and changes no argument and no result (7.7 rule 10).
func WrapTitles(run spec.Runner, r *Recorder, l Link) (spec.Runner, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return func(ctx context.Context, argv []string) (out []byte, err error) {
		program, op := "", ""
		if len(argv) > 0 {
			program = argv[0]
		}
		if len(argv) > 1 {
			op = argv[1]
		}
		err = r.CallContext(ctx, l.Adapter, op, program, func() (Sent, error) {
			out, err = run(ctx, argv)
			n := int64(len(out))
			return Sent{In: &n}, err
		})
		return out, err
	}, nil
}
