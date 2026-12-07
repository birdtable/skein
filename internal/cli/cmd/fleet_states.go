package cmd

// What a read of what runs asks its launcher, side by side (#3862).

import (
	"context"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// statesAtOnce is how many sessions a read asks its launcher about at once.
// A launcher may answer one workspace a call, about 1.7 s each on a loaded Mac,
// so a fleet's sessions asked in turn took 14 s of every send and park.
const statesAtOnce = 8

// heldState is what the launcher said of one session it holds.
type heldState struct {
	hold spec.Holding
	err  error
}

// states is the launcher's word on each of held, in held's order, asked
// statesAtOnce at a time.
func (fl *crew) states(ctx context.Context, held []spec.Handle) []heldState {
	out := make([]heldState, len(held))
	room := make(chan struct{}, statesAtOnce)
	var wg sync.WaitGroup
	for i, h := range held {
		room <- struct{}{}
		wg.Go(func() {
			defer func() { <-room }()
			out[i].hold, _, out[i].err = fl.Launcher.State(ctx, h)
		})
	}
	wg.Wait()
	return out
}
