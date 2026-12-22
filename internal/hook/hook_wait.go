package hook

// The stop's wait. A note's wake was FileChanged on the inbox, and
// FileChanged rides the OS's file events: on 29 Nov the Mac's fseventsd
// dropped most of them, and a session idle at its prompt reaches no Stop to
// be handed its notes at. So the Stop's second entry, asyncRewake,
// waits in the background while the session sits there, and when something
// may have come asks the watchers what they have, as FileChanged does: an
// exit 2 with their words wakes the session (R10: the runtime's own wake,
// called).
//
// What it waits on is one read held open at the Engine, answered when a
// note that wakes comes for the agent or its inbox is nudged, so an idle
// session makes no call to the socket while nothing comes. Each
// WaitClock.Check it looks, with no call, whether it should end and at each
// watched file's size and time, so a wake the Engine never told is late and
// not lost. Where the read can't be held, an Engine that is down among
// them, it looks at the files each WaitClock.Poll, which no lost event can
// hide, and tries the read again less and less often (R9).
//
// One wait runs per agent: each claims the agent's wait file as it starts,
// and an older one that finds the file naming another ends, before it would
// deliver. A wait also ends when the session's process does (sessionEnded),
// and before the hook's timeout. Each end says nothing and exits 0 (R9). In
// print mode no wait starts: such a session does not end while one runs.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A WaitClock is the wait's clock, its session's end and the read it holds. Each
// zero field is the real one; the tests hand in fast ones.
type WaitClock struct {
	// Poll is how often the files are looked at while no read is held, and
	// how long after a stop the first look is; Check how often they are
	// while one is; Settle how long after the Engine told of a note it is
	// looked for, so FileChanged, which the same note fires, takes it first
	// where it runs; Limit the whole wait.
	Poll, Check, Settle, Limit time.Duration
	Sleep                      func(time.Duration)
	Ended                      func() bool
	// Hold waits up to wait for a note past the mark after, or a nudge, in
	// one read, and is the mark to wait past next (inbox.NoteWithin).
	Hold func(ctx context.Context, after int, wait time.Duration) (int, error)
}

// holdRetryMost is the most a read that could not be held waits to be tried
// again.
const holdRetryMost = time.Minute

// real is c with each zero field filled, for d's agent.
func (c WaitClock) real(d Deps) WaitClock {
	c.Poll = cmp.Or(c.Poll, 2*time.Second)
	c.Check = cmp.Or(c.Check, 30*time.Second)
	c.Settle = cmp.Or(c.Settle, 500*time.Millisecond)
	c.Limit = cmp.Or(c.Limit, time.Duration(timeoutWait-60)*time.Second) // under the hook's own timeout
	if c.Sleep == nil {
		c.Sleep = time.Sleep
	}
	if c.Ended == nil {
		c.Ended = sessionEnded(d.Env.PID)
	}
	if c.Hold == nil {
		c.Hold = func(ctx context.Context, after int, wait time.Duration) (int, error) {
			return inbox.NoteWithin(ctx, d.Dirs, d.Env.Project, d.Env.Agent, after, wait)
		}
	}
	return c
}

// sessionEnded is whether the session whose process is pid has ended: that
// process is gone, or its pid is another's by its start time. The wait's own
// parent does not say it, being the small hook program, which lives while it
// waits for skein, and on Windows a parent's pid never changes. The parent is
// what is watched only where the runtime named no pid or its start can't be
// read. A read that fails later is not an end.
func sessionEnded(pid int) func() bool {
	if pid > 0 {
		start, err := proc.Start(pid)
		if err == nil {
			return func() bool { return proc.Alive(pid, start) == spec.No }
		}
		if errors.Is(err, proc.ErrGone) {
			return func() bool { return true }
		}
	}
	parent := os.Getppid()
	return func() bool { return os.Getppid() != parent }
}

// waitAtStop waits for something to tell the session while it is at its
// prompt, and returns 2 once the watchers said it, else 0.
func waitAtStop(in spec.Event, d Deps) int {
	me := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	if claimWait(d, me) != nil {
		return 0
	}
	clk := d.Wait.real(d)
	over := func() bool { return !waitHeld(d, me) || clk.Ended() }
	var h holding
	seen, told := "", false // so the first look asks too: what landed before this wait began
	pause := clk.Poll
	for start := time.Now(); time.Since(start) < clk.Limit; {
		clk.Sleep(pause)
		if over() {
			return 0
		}
		if now := stamps(d); told || now != seen {
			seen = now
			if wakeWatchers(in, d) == 2 {
				return 2
			}
		}
		pause = clk.Poll
		if told = h.wait(d.ctx(), clk, clk.Limit-time.Since(start), func() bool { return over() || stamps(d) != seen }); told {
			pause = clk.Settle
		}
	}
	return 0
}

// holding is the wait's read at the Engine: the mark it waits past, and,
// after a try that held nothing, when it is tried again and how long the
// try after that waits.
type holding struct {
	after int
	next  time.Time
	retry time.Duration
}

// wait holds one read up to limit and is whether to look at once: the read
// answered, or look, asked each clk.Check, said so. false where the read is
// not to be tried yet or could not be held. A read answered inside clk.Poll
// with no note was held by nothing, or by an Engine that can't, so the next
// try waits too.
func (h *holding) wait(ctx context.Context, clk WaitClock, limit time.Duration, look func() bool) bool {
	began := time.Now()
	if limit <= 0 || began.Before(h.next) {
		return false
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type answer struct {
		mark int
		err  error
	}
	done, after := make(chan answer, 1), h.after // read here: the call may outlive this one
	go func() {
		mark, err := clk.Hold(ctx, after, limit)
		done <- answer{mark, err}
	}()
	check := time.NewTicker(clk.Check)
	defer check.Stop()
	for {
		select {
		case <-check.C:
			if look() {
				return true
			}
		case a := <-done:
			if a.err != nil || (a.mark == h.after && time.Since(began) < clk.Poll) {
				h.retry = min(max(2*h.retry, clk.Poll), holdRetryMost)
				h.next = time.Now().Add(h.retry)
				return a.err == nil
			}
			h.after, h.retry = a.mark, 0
			return true
		}
	}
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
