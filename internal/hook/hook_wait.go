package hook

// The stop's wait (#3496). A note's wake was FileChanged on the inbox, and
// FileChanged rides the OS's file events: on 29 Nov the Mac's fseventsd
// dropped most of them, and a session idle at its prompt reaches no Stop to
// be handed its notes at (#3486). So the Stop's second entry, asyncRewake,
// waits in the background while the session sits there, reads each watched
// file's size and time every waitPoll, which no lost event can hide, and
// when one moves asks the watchers what they have, as FileChanged does: an
// exit 2 with their words wakes the session (R10:
// the runtime's own wake, called).
//
// One wait runs per agent: each claims the agent's wait file as it starts,
// and an older one that finds the file naming another ends. A wait also
// ends when the session's process does, its parent then being another, and
// before the hook's timeout. Each end says nothing and exits 0 (R9). In
// print mode no wait starts: such a session does not end while one runs.

import (
	"cmp"
	"fmt"
	"os"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A WaitClock is the wait's clock and its parent. Each zero field is the
// real one; the tests hand in fast ones.
type WaitClock struct {
	Poll, Limit time.Duration
	Sleep       func(time.Duration)
	Parent      func() int
}

// real is c with each zero field filled.
func (c WaitClock) real() WaitClock {
	c.Poll = cmp.Or(c.Poll, 2*time.Second)
	c.Limit = cmp.Or(c.Limit, time.Duration(timeoutWait-60)*time.Second) // under the hook's own timeout
	if c.Sleep == nil {
		c.Sleep = time.Sleep
	}
	if c.Parent == nil {
		c.Parent = os.Getppid
	}
	return c
}

// waitAtStop waits for a watched file to change while the session is at
// its prompt, and returns 2 once the watchers said something, else 0.
func waitAtStop(in spec.Event, d Deps) int {
	me := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	if claimWait(d, me) != nil {
		return 0
	}
	clk := d.Wait.real()
	parent := clk.Parent()
	seen := "" // so the first look asks too: what landed before this wait began
	for start := time.Now(); time.Since(start) < clk.Limit; {
		clk.Sleep(clk.Poll)
		if !waitHeld(d, me) || clk.Parent() != parent {
			return 0
		}
		now := stamps(d)
		if now == seen {
			continue
		}
		seen = now
		if wakeWatchers(in, d) == 2 {
			return 2
		}
	}
	return 0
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

// waitHeld is whether the agent's wait is still who.
func waitHeld(d Deps, who string) bool {
	return inbox.WaitHeld(d.Dirs, d.Env.Project, d.Env.Agent, who)
}
