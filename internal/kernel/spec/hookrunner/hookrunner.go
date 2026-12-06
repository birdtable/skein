// Package hookrunner is the HookRunner port: a team hook is a program the
// team names, and only an adapter runs a program, so the guards hand a hook
// and the event to a Runner and read back what it did. The port is a slot
// beyond the capabilities the kernel declares;
// its adapter comes later, its fake is here, and Contract holds every
// implementation to the same promises.
package hookrunner

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Hook is one team hook: its name in the team's file and the program it
// runs, the program first.
type Hook struct {
	Name string
	Argv []string
}

// A Result is what one run of a hook did. Exit is the program's exit code,
// and -1 where it did not exit of its own: Err then says why, a context's
// end or a program that could not start: a run that did not finish is
// never exit 0.
type Result struct {
	Exit    int
	Stdout  []byte
	Stderr  []byte
	Elapsed time.Duration
	Err     error
}

// ErrNoProgram is a hook that names no program to run.
var ErrNoProgram = errors.New("the hook names no program")

// A Runner runs a team hook's program on an event and returns its result.
// It returns when ctx ends, with ctx's error in the result.
type Runner interface {
	Run(ctx context.Context, h Hook, e spec.Event) Result
}

// A Case is a Runner to hold to the contract and a hook it runs to exit 0.
type Case struct {
	Runner Runner
	OK     Hook
}

// Contract holds a Runner to the port's promises: a hook it runs exits as
// it says, a hook with no program and a context already ended are an error
// and exit -1, never a run that passed, and no run takes negative time.
// Every implementation's test calls it with a factory of fresh cases.
func Contract(t *testing.T, factory func(*testing.T) Case) {
	t.Helper()
	event := spec.Event{Kind: "PreToolUse"}
	for _, p := range []struct {
		name  string
		check func(*testing.T, Case)
	}{
		{"a hook that runs reports its exit", func(t *testing.T, c Case) {
			if r := c.Runner.Run(t.Context(), c.OK, event); r.Err != nil || r.Exit != 0 || r.Elapsed < 0 {
				t.Errorf("%s: exit %d, %v, %s", c.OK.Name, r.Exit, r.Err, r.Elapsed)
			}
		}},
		{"a hook with no program is an error, not a pass", func(t *testing.T, c Case) {
			r := c.Runner.Run(t.Context(), Hook{Name: "empty"}, event)
			if !errors.Is(r.Err, ErrNoProgram) || r.Exit != -1 {
				t.Errorf("exit %d, %v, want -1 and ErrNoProgram", r.Exit, r.Err)
			}
		}},
		{"an ended context ends the run, and is no pass", func(t *testing.T, c Case) {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			r := c.Runner.Run(ctx, c.OK, event)
			if !errors.Is(r.Err, context.Canceled) || r.Exit != -1 {
				t.Errorf("exit %d, %v, want -1 and context.Canceled", r.Exit, r.Err)
			}
		}},
	} {
		t.Run(p.name, func(t *testing.T) { p.check(t, factory(t)) })
	}
}
