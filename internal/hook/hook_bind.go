package hook

// The bind's wake. The runtime watches the agent's files only once the
// brief's entry has answered with their names, seconds after the session
// began. A note held before that, and every nudge for it, changes a file
// nobody watches yet, so no FileChanged ever comes for it. The second
// SessionStart entry is what delivers it, so it looks after the watch is set
// and never before: a look as the session starts misses each note held
// between that look and the watch.
//
// Looking late costs nothing: the runtime holds a session's first prompt
// until the brief's entry has answered.

import (
	"cmp"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A BindClock is the clock of the bind's wake, and its session's end. Each
// zero field is the real one; the tests hand in fast ones.
type BindClock struct {
	// Poll is how often the brief's answer is looked for, Limit how long,
	// and Settle how long after it the runtime is given to set its watch.
	Poll, Limit, Settle time.Duration
	Sleep               func(time.Duration)
	Ended               func() bool
}

// real is c with each zero field filled, for d's agent.
func (c BindClock) real(d Deps) BindClock {
	c.Poll = cmp.Or(c.Poll, 250*time.Millisecond)
	c.Limit = cmp.Or(c.Limit, timeoutBrief*time.Second) // past it the runtime has cut the brief's entry off
	c.Settle = cmp.Or(c.Settle, 2*time.Second)
	if c.Sleep == nil {
		c.Sleep = time.Sleep
	}
	if c.Ended == nil {
		c.Ended = proc.SessionEnded(d.Env.PID)
	}
	return c
}

// wakeAtBind wakes the session with what was held while it started, once
// its watch is set, and returns 2 when there was something, else 0. A
// brief's entry that never answers leaves a session that watches nothing,
// so what is held by the limit is delivered all the same.
func wakeAtBind(in spec.Event, d Deps) int {
	clk := d.AtBind.real(d)
	from := time.Now().Add(-clk.Limit) // the brief's entry may have answered before this one ran
	answered := func() bool {
		return inbox.Answered(d.Dirs, d.Env.Project, d.Env.Agent, in.Session, from)
	}
	for waited := time.Duration(0); waited < clk.Limit && !answered(); waited += clk.Poll {
		if clk.Ended() {
			return 0
		}
		clk.Sleep(clk.Poll)
	}
	clk.Sleep(clk.Settle)
	if clk.Ended() {
		return 0
	}
	return wakeWatchers(in, d)
}
