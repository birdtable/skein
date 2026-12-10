package cmd

// What send waits on after it posts: the hook's delivery, for a bounded
// time.

import (
	"os"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// deliveredWithin is how long send waits, after nudging a running agent, for
// its hook to take the notes held for it; SKEIN_SEND_WAIT (a duration, 0 for
// none) overrides it, as the tests that run send many times do.
var deliveredWithin = 5 * time.Second

// stillHeld is how many notes wait in name's inbox once deliveredWithin has
// passed without its hook taking them: 0 when it did, or when send is not to wait.
func stillHeld(d paths.Dirs, project, name string) int {
	wait := deliveredWithin
	if d, err := time.ParseDuration(os.Getenv("SKEIN_SEND_WAIT")); err == nil {
		wait = d
	}
	if wait <= 0 {
		return 0
	}
	// One call, held at the Engine until the inbox empties or the wait
	// ends, renewed at the door's limit. A store that answers at once (an
	// Engine that does not hold the read) is asked again every 100 ms, as
	// before.
	for end := time.Now().Add(wait); ; {
		asked := time.Now()
		n, err := inbox.PendingWithin(d, project, name, min(time.Until(end), spec.EngineWaitMost))
		if err != nil || n == 0 {
			return 0
		}
		if !time.Now().Before(end) {
			return n
		}
		time.Sleep(max(0, 100*time.Millisecond-time.Since(asked)))
	}
}
