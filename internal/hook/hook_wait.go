package hook

// The wait at a stop as skein's own hook runs it: hookask's loop (wait.go
// there says what it waits on and when it ends), over this process's
// watchers. The small hook program runs the same loop itself, and skein then
// only looks, once (hookask.EnvLook).

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// WaitClock is hookask's, the wait's clock: a nil Ended or Hold is the real
// one, for the Deps' agent.
type WaitClock = hookask.WaitClock

// waitAtStop waits for something to tell the session while it is at its
// prompt, and returns 2 once the watchers said it, else 0. Started by the
// small hook program, which waits itself, it looks once.
func waitAtStop(in spec.Event, d Deps) int {
	if d.Env.Look {
		return wakeWatchers(in, d)
	}
	clk := d.Wait
	if clk.Ended == nil {
		clk.Ended = proc.SessionEnded(d.Env.PID)
	}
	if clk.Hold == nil {
		clk.Hold = func(ctx context.Context, after int, wait time.Duration) (int, error) {
			return inbox.NoteWithin(ctx, d.Dirs, d.Env.Project, d.Env.Agent, after, wait)
		}
	}
	return hookask.Waiting{
		Clock:  clk,
		Claim:  func(who string) error { return claimWait(d, who) },
		Held:   func(who string) bool { return inbox.WaitHeld(d.Dirs, d.Env.Project, d.Env.Agent, who) },
		Stamps: func() string { return stamps(d) },
		First:  true, // what landed before this wait began: a look costs this process nothing more
		Look:   func() bool { return wakeWatchers(in, d) == 2 },
	}.Run(d.ctx())
}

// stamps is every watched file's size and time, one string to compare.
func stamps(d Deps) string {
	var paths []string
	for _, w := range d.Watchers {
		if path, err := w.Path(d.Env.Project, d.Env.Agent); err == nil {
			paths = append(paths, path)
		}
	}
	return inbox.Stamp(paths...)
}

// claimWait names who the agent's one wait is now.
func claimWait(d Deps, who string) error {
	return inbox.ClaimWait(d.Dirs, d.Env.Project, d.Env.Agent, who)
}
