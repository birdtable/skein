package enginecmd

// What a worker has done so far of the Command in its hand, told the Engine
// as it lands, so the command that waits says each agent's line then.

import (
	"context"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// landingKey holds, in the context a Command is done in, what tells the
// Engine its actions so far.
type landingKey struct{}

// Landed is what a Command done in ctx calls with every action it did so
// far, each time it did one more: it never waits on the Engine. nil where
// nobody is told.
func Landed(ctx context.Context) func(so []spec.EngineAction) {
	if tell, ok := ctx.Value(landingKey{}).(func([]spec.EngineAction)); ok {
		return tell
	}
	return nil
}

// landing is ctx for the Command id, its Landed told to cmds one call at a
// time beside the work, the newest word alone where the Engine is slower
// than the work, and what ends the telling, a call under way with it. A call
// that fails is left: Done tells it all again.
func landing(ctx context.Context, cmds spec.EngineCommands, id string) (context.Context, func()) {
	telling, stop := context.WithCancel(ctx)
	var mu sync.Mutex // one teller at a time, so the send below finds room
	next := make(chan []spec.EngineAction, 1)
	tell := func(so []spec.EngineAction) {
		mu.Lock()
		defer mu.Unlock()
		select {
		case <-next:
		default:
		}
		next <- so
	}
	ended := make(chan struct{})
	step.Go(ctx, func() {
		defer close(ended)
		for {
			select {
			case so := <-next:
				_ = cmds.Landed(telling, id, so) //nolint:errcheck // Done tells it all again
			case <-telling.Done():
				return
			}
		}
	})
	return context.WithValue(ctx, landingKey{}, tell), func() {
		stop()
		<-ended
	}
}
