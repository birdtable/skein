package process

// The engine says it is up: each spec.EngineBeatEvery and at its end, the
// run in the machine's database is written again with when it was last up.

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// beating calls also now, then every spec.EngineBeatEvery, until the
// returned stop is called, which calls it once more.
func beating(also func()) (stop func()) {
	also()
	done, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		tick := time.NewTicker(spec.EngineBeatEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				also()
			}
		}
	}()
	return func() {
		close(done)
		<-ended
		also()
	}
}
