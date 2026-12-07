package main

// A hook's question, answered by the code the hook runs, with Claude Code's
// reading of the payload and its way of writing a refusal.

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/machine"
	"github.com/birdtable/skein/internal/adapters/runtime/claude"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

func init() { //nolint:gochecknoinits // the runtime's seams, set as cmd/skein sets them
	hook.ReadEvent = claude.ReadEvent
	hook.Encode, hook.EncodeDeny = claude.Encode, claude.EncodeDeny
	hook.ReadScreen = machine.Screen
}

// decide answers over d, skein's folders. A runtime this program has no
// reading of is left to the hook.
func decide(d paths.Dirs) process.Decide {
	return func(ctx context.Context, ask spec.HookAsk, put process.PutEvent) (spec.HookAnswer, error) {
		if ask.Runtime != hook.Runtime {
			return spec.HookAnswer{}, door.ErrHooksOwn
		}
		return hook.Answer(ctx, ask, hook.Machine(d).RecordsInto(ctx, put), nil)
	}
}
