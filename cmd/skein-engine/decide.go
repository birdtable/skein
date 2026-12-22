package main

// A hook's question, answered by the code the hook runs, with Claude Code's
// reading of the payload and its way of writing a refusal.

import (
	"context"
	"errors"
	"fmt"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // the runtime's seams, set as cmd/skein sets them
	hook.ReadEvent = claude.ReadEvent
	hook.Encode, hook.EncodeDeny = claude.Encode, claude.EncodeDeny
	hook.ReadScreen = machine.Screen
}

// decide answers over skein's folders as the fleet's own environment names
// them, and as getenv, this program's, does for the rest, and runs git with
// the fleet's home and PATH, so a guard reads the roster, the phase and the
// repo its session reads. A runtime this program has no reading of, or
// folders that can't be read, are no answer, as is an event only the hook's
// own process answers. A refusal that names a command
// names skein, the program by its full path, never the engine's own.
func decide(getenv func(string) string, skein string) process.Decide {
	return func(ctx context.Context, ask spec.HookAsk, fleet spec.Fleet, put process.PutEvent, binds spec.BindingRows) (spec.HookAnswer, error) {
		if ask.Runtime != hook.Runtime {
			return spec.HookAnswer{}, door.ErrHooksOwn
		}
		d, err := dirs.ReadHere(func(name string) string {
			if v, ok := fleet.Env[name]; ok {
				return v
			}
			return getenv(name)
		})
		if err != nil {
			return spec.HookAnswer{}, fmt.Errorf("%s's folders can't be read: %w", fleet.Name, err)
		}
		m := hook.Machine(d)
		m = hook.FromRegistry(m, d) //nolint:contextcheck // the registry bounds its own wait on the Engine
		m.Ticket = nil              // an answer here waits on no call to the forge, whatever is wired for a loop
		m.Jobs = hook.JobsAs(d, skein)
		m.Bind, m.Bound = hook.BindingsIn(ctx, binds)
		if ask.Guard == "" {
			// The plain entry's answer waits on no row: its events are kept
			// unsent, which the Engine takes in below every request.
			put = func(context.Context, spec.SpoolEvent, []byte) error { return hook.ErrLater }
		}
		a, err := hook.Answer(gitread.WithEnv(ctx, fleet.Env), ask, m.RecordsInto(ctx, put), nil)
		if errors.Is(err, hook.ErrHooksOwn) {
			return spec.HookAnswer{}, door.ErrHooksOwn
		}
		return a, err
	}
}
