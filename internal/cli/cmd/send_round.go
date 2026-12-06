package cmd

// What send waits on after it posts: the project's round lock, asked once
// (#3862), then the hook's delivery, for a bounded time (#3487, #239).

import (
	"context"
	"os"
	"time"

	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// roundLock is the round lock under dirs within d, or until ctx ends, else false and its holder (warned if untakable).
func roundLock(ctx context.Context, dirs paths.Dirs, project string, d time.Duration) (*plan.WatchLock, plan.Rounding, bool) {
	path, err := projectFile(dirs, project, "round.lock")
	if err == nil {
		l, by, ok, lerr := plan.LockRoundWithin(ctx, path, d)
		if lerr == nil {
			return l, by, ok
		}
		err = lerr
	}
	ui.Warn("could not take %s's round lock, so a running watch may plan the same start: %v", project, err)
	return nil, plan.Rounding{}, true
}

// roundBusy is send's and release's queued ending, refused (#3597, #3587).
func roundBusy(d paths.Dirs, project, name string, by plan.Rounding) int {
	w, runs := watching(d, project)
	ui.End(ui.NeedsYou(lifecycle.QueuedUnderRound(project, name, by.Words(fleetNow()), names.Expand(names.Tool+" {send}"), runs, w.PID), names.Expand(names.Tool+" {release} "+name+" --apply")))
	return ending.Code(ending.Refused) // the ending's own 0 would read as delivered
}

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
