package cmd

// What send waits on after it posts: the hook's delivery, for a bounded
// time.

import (
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// deliveredWithin is how long send waits, after nudging a running agent, for
// its hook to take the notes held for it; SKEIN_SEND_WAIT (a duration, 0 for
// none) overrides it, as the tests that run send many times do.
var deliveredWithin = 5 * time.Second

// stillHeld is how many notes wait in name's inbox once deliveredWithin has
// passed without its hook taking them, 0 when it did, and the read's error;
// waited is false where send is not to wait, and the count is then one
// read at once. Either way it is the send's one read after its nudge.
func stillHeld(d paths.Dirs, project, name string) (left int, waited bool, err error) {
	wait := deliveredWithin
	if d, err := time.ParseDuration(os.Getenv("SKEIN_SEND_WAIT")); err == nil {
		wait = d
	}
	left, err = lifecycle.HeldWithin(d, project, name, max(0, wait))
	return left, wait > 0, err
}
