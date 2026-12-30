package cmd

// What send waits on after it posts: the hook's delivery, for a bounded
// time.

import (
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// deliveredWithin is how long a nudged agent's hook has to take the notes held
// for it, before a send that waits, or the fleet's loop, takes them for left;
// SKEIN_SEND_WAIT overrides it (hookWait).
var deliveredWithin = 5 * time.Second

// hookWait is deliveredWithin, or SKEIN_SEND_WAIT where it is set: a duration,
// 0 for never taking a note for left, as the tests that run send often do.
func hookWait() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("SKEIN_SEND_WAIT")); err == nil {
		return d
	}
	return deliveredWithin
}

// stillHeld is how many notes wait in name's inbox once hookWait has
// passed without its hook taking them, 0 when it did, and the read's error;
// waited is false where send is not to wait, and the count is then one
// read at once. Either way it is the send's one read after its nudge.
func stillHeld(d paths.Dirs, project, name string) (left int, waited bool, err error) {
	wait := hookWait()
	left, err = lifecycle.HeldWithin(d, project, name, max(0, wait))
	return left, wait > 0, err
}
