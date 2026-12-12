package lifecycle

import (
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// HeldWithin is how many notes still wait in agent's inbox once wait has
// passed without its hook taking them: 0 when it did, and the read's error
// where the inbox can't be read. It is one call the Engine holds until the
// inbox empties, renewed at the door's limit; a store that answers at once
// (an Engine that does not hold the read) is asked again every 100 ms. A
// wait of 0 or less is one read, answered at once.
func HeldWithin(dirs paths.Dirs, project, agent string, wait time.Duration) (int, error) {
	for end := time.Now().Add(wait); ; {
		asked := time.Now()
		n, err := inbox.PendingWithin(dirs, project, agent, max(0, min(time.Until(end), spec.EngineWaitMost)))
		if err != nil || n == 0 || !time.Now().Before(end) {
			return n, err
		}
		time.Sleep(max(0, 100*time.Millisecond-time.Since(asked)))
	}
}
