package hookask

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
// Both hook programs run this loop. The small one waits for a session in a
// fraction of skein's memory, and starts skein for a look alone
// (EnvLook): what there is to say, and the saying of it, stay skein's.
//
// One wait runs per agent: each claims the agent's wait file as it starts,
// and an older one that finds the file naming another ends, before it would
// deliver. A wait also ends when the session's process does, and before the
// hook's timeout. Each end says nothing and exits 0 (R9). In print mode no
// wait starts: such a session does not end while one runs.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/step"
)

// A WaitClock is the wait's clock, its session's end and the read it holds.
// Each zero duration and a nil Sleep are the real ones; the tests hand in
// fast ones.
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

// real is c with each zero duration and a nil Sleep filled.
func (c WaitClock) real() WaitClock {
	c.Poll = cmp.Or(c.Poll, 2*time.Second)
	c.Check = cmp.Or(c.Check, 30*time.Second)
	c.Settle = cmp.Or(c.Settle, 500*time.Millisecond)
	c.Limit = cmp.Or(c.Limit, (TimeoutWait-60)*time.Second) // under the hook's own timeout
	if c.Sleep == nil {
		c.Sleep = time.Sleep
	}
	return c
}

// A Waiting is one agent's wait at a stop and what it runs over: the clock;
// Claim, which names who the agent's one wait is now, and Held, whether it
// is still who; Stamps, every watched file's size and time as one string;
// First, whether the first look asks though no file has changed since the
// wait began; and Look, which asks the watchers and is whether they woke
// the session.
type Waiting struct {
	Clock  WaitClock
	Claim  func(who string) error
	Held   func(who string) bool
	Stamps func() string
	First  bool
	Look   func() bool
}

// Run waits for something to tell the session while it is at its prompt,
// and is 2 once Look said it, else 0.
func (w Waiting) Run(ctx context.Context) int {
	me := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	if w.Claim(me) != nil {
		return 0
	}
	clk := w.Clock.real()
	over := func() bool { return !w.Held(me) || clk.Ended() }
	var h holding
	seen, told := "", w.First
	if !w.First {
		seen = w.Stamps()
	}
	pause := clk.Poll
	for start := time.Now(); time.Since(start) < clk.Limit; {
		clk.Sleep(pause)
		if over() {
			return 0
		}
		if now := w.Stamps(); told || now != seen {
			seen = now
			if w.Look() {
				return 2
			}
		}
		pause = clk.Poll
		if told = h.wait(ctx, clk, clk.Limit-time.Since(start), func() bool { return over() || w.Stamps() != seen }); told {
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
		var mark int
		err := step.Guard(ctx, func() (err error) {
			mark, err = clk.Hold(ctx, after, limit)
			return err
		})()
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

// PrintSession is whether the session answers one prompt and ends, as the
// runtime tells each of its hooks (spec.Event's PrintMode).
func PrintSession(get func(string) string) bool {
	return get("CLAUDE_CODE_ENTRYPOINT") == "sdk-cli"
}

// serveWait is Serve for the wait at a stop: it waits itself, and has skein
// look when something may have come. What skein's own entry answers 0
// without a wait, it does too.
func serveWait(ctx context.Context, env Env, p Ports) int {
	if !env.Skein() || env.Mismatch() != "" || PrintSession(p.Getenv) {
		drain(p.In)
		return 0
	}
	state, err := p.State()
	if err != nil || !filepath.IsAbs(state) {
		return p.HandOff(p.In, nil) // skein's hook says what it could not read
	}
	payload, err := io.ReadAll(p.In)
	if err != nil || !json.Valid(payload) {
		return 0
	}
	w := p.Wait(state, env)
	w.Look = func() bool { return p.Look(bytes.NewReader(payload)) == 2 }
	return w.Run(ctx)
}
