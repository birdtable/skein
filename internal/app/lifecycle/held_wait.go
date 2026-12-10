package lifecycle

import (
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// HeldWithin is how many notes still wait in agent's inbox once wait has
// passed without its hook taking them: 0 when it did, and 0 where the inbox
// can't be read (Held says so where it matters). It is one call the Engine
// holds until the inbox empties, renewed at the door's limit; a store that
// answers at once (an Engine that does not hold the read) is asked again
// every 100 ms.
func HeldWithin(dirs paths.Dirs, project, agent string, wait time.Duration) int {
	for end := time.Now().Add(wait); ; {
		asked := time.Now()
		n, err := inbox.PendingWithin(dirs, project, agent, min(time.Until(end), spec.EngineWaitMost))
		if err != nil || n == 0 {
			return 0
		}
		if !time.Now().Before(end) {
			return n
		}
		time.Sleep(max(0, 100*time.Millisecond-time.Since(asked)))
	}
}
