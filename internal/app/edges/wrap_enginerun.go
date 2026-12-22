package edges

import "github.com/birdtable/skein/internal/kernel/spec"

// WrapEngineRun returns a start of the Engine's program that calls run
// through r, one edge event per start, its op "start" and its target the
// program, and l, the start's row, which cmd/skein's wiring names,
// registered in Linked; it is an error only where Register refuses l. It
// holds no state of its own and changes no argument and no result (7.7
// rule 10).
func WrapEngineRun(run func(program, log string, env []string) (spec.EngineStarted, error), r *Recorder, l Link) (func(program, log string, env []string) (spec.EngineStarted, error), error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return func(program, log string, env []string) (ran spec.EngineStarted, err error) {
		err = r.Call(l.Adapter, "start", program, func() (Sent, error) {
			var e error
			ran, e = run(program, log, env)
			return Sent{}, e
		})
		return ran, err
	}, nil
}
