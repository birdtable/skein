package cmd

// What send waits on after it posts: the hook's delivery, for a bounded
// time (#3487, #239).

import (
	"os"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/paths"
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
	for end := time.Now().Add(wait); ; time.Sleep(100 * time.Millisecond) {
		n, err := inbox.Pending(d, project, name)
		if err != nil || n == 0 {
			return 0
		}
		if !time.Now().Before(end) {
			return n
		}
	}
}
