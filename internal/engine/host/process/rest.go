package process

// The engine's rest: asked once a Tick, it ends its own run after one whole
// grace in which nothing needed it. A session's hook never starts it, so
// it never leaves one that lives; a person's next command that needs it
// starts it again.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// restAsks is how many times in a grace the engine asks whether it is
// needed, at most once a restMost.
const (
	restAsks = 5
	restMost = time.Minute
)

// RestedLine is the ledger line after head on machine's chain that says the
// engine stopped by itself at at, nothing having needed it for grace, as
// the bytes a store appends.
type RestedLine func(head spec.Head, machine, project string, at time.Time, grace time.Duration) ([]byte, error)

// need is what the engine's last ask found: why it is needed, "" for
// nothing, and then when it ends if nothing comes.
type need struct {
	why  string
	ends time.Time
}

// A reasonToStay says why the engine is needed now, "" where it is not. An
// error is a source that could not be read.
type reasonToStay func(ctx context.Context) (why string, err error)

// resting is how long the engine has gone with no reason to stay: since is
// when the first ask with none was made, zero while there is one.
type resting struct {
	grace time.Duration
	since time.Time
}

// rests is whether the engine may end at at, told why it is needed then, ""
// for nothing: once a whole grace has passed with no reason, and a reason
// starts the grace again.
func (r *resting) rests(at time.Time, why string) bool {
	if why != "" {
		r.since = time.Time{}
		return false
	}
	if r.since.IsZero() {
		r.since = at
	}
	return at.Sub(r.since) >= r.grace
}

// heldUp is the first reason from gives, "" where none does. A source that
// can't be read is a reason, since an unread session is never a stopped one
// (R5).
func heldUp(ctx context.Context, from []reasonToStay) string {
	for _, f := range from {
		why, err := f(ctx)
		if err != nil {
			return "what needs the Engine could not be read: " + err.Error()
		}
		if why != "" {
			return why
		}
	}
	return ""
}

// A gate is the engine's door as its rest asks of it (door.Door).
type gate interface {
	Asked() (open string, last time.Time)
	Hold() bool
	LetIn(gone bool)
}

// restsWhenUnneeded asks every fifth of the grace, a minute at most, whether
// anything needs the engine, d saying who calls its door, and ends the
// run with spec.ErrEngineRested once nothing has for the whole of it, each
// owned fleet's ledger saying so. A run its login unit started is the
// machine's to keep up, and never ends itself. Before it ends, the calls
// that come wait at the door while the rest is asked once more, so a start a
// command just queued is seen, and none is taken that would be lost.
func (f *Fleets) restsWhenUnneeded(ctx context.Context, c Config, now func() time.Time, d gate, end context.CancelCauseFunc) {
	if c.RestAfter == nil || c.StartedBy == spec.EngineStartedByService {
		return
	}
	rows := []reasonToStay{f.jobsNeed(c), f.fleetsNeed(c.Alive), f.probesNeed(c)}
	from := append([]reasonToStay{callsNeed(d.Asked)}, rows...)
	var r resting
	for {
		r.grace = c.RestAfter()
		why := heldUp(ctx, from)
		if ctx.Err() != nil {
			return // it is ending already, which is no reason of its own
		}
		at := now()
		rests := r.rests(at, why)
		if rests && !d.Hold() {
			// A call is open or just ended: the grace starts again, and the
			// next ask names that call, unless it is the one asking why.
			r.since, rests = at, false
		}
		if rests {
			if why = heldUp(ctx, rows); why != "" {
				d.LetIn(false)
			}
			rests = why == "" || r.rests(at, why)
		}
		if rests {
			said(c.Say)("nothing has needed the Engine for %s, so it stops; the next command that needs it starts it", r.grace)
			end(spec.ErrEngineRested)
			d.LetIn(true)
			f.saysRested(context.WithoutCancel(ctx), c, at, r.grace)
			return
		}
		n := need{why: why}
		if why == "" {
			n.ends = r.since.Add(r.grace)
		}
		f.need.Store(&n)
		wait := time.NewTimer(min(r.grace/restAsks, restMost))
		select {
		case <-ctx.Done():
			wait.Stop()
			return
		case <-wait.C:
		}
	}
}

// callsNeed is a call open at the door, a view that follows the commits
// among them, or one that ended since the last ask: a person types several
// commands in a row.
func callsNeed(asked func() (string, time.Time)) reasonToStay {
	var before time.Time
	return func(context.Context) (string, error) {
		who, last := asked()
		moved := last.After(before)
		before = last
		switch {
		case who != "":
			return who + " is connected", nil
		case moved:
			return "a command asked it a moment ago", nil
		}
		return "", nil
	}
}

// jobsNeed is work of the engine's own: a backup, an export or a restore,
// which hold copying, a sweep and its compaction, an event not stored yet,
// and a skein job on this machine, whose end the engine records.
func (f *Fleets) jobsNeed(c Config) reasonToStay {
	return func(context.Context) (string, error) {
		if !f.copying.TryLock() {
			return "a backup or an export runs", nil
		}
		f.copying.Unlock()
		if f.tidying.Load() {
			return "a database is swept", nil
		}
		if c.Waiting != nil {
			n, _, err := c.Waiting()
			if err != nil {
				return "", fmt.Errorf("the events that wait to be stored: %w", err)
			}
			if n > 0 {
				return fmt.Sprintf("%d events wait to be stored", n), nil
			}
		}
		if c.Jobs != nil {
			job, err := c.Jobs()
			if err != nil {
				return "", fmt.Errorf("the jobs that run: %w", err)
			}
			if job != "" {
				return "a " + job + " job runs", nil
			}
		}
		return "", nil
	}
}

// probesNeed is a probe of an owned fleet: the engine runs it on its timer
// for as long as machine.toml names it, and nothing else does.
func (f *Fleets) probesNeed(c Config) reasonToStay {
	return func(context.Context) (string, error) {
		if c.Probes == nil || c.ProbeRun == nil || !hostsHere(c) {
			return "", nil // probing runs none either
		}
		for _, fl := range f.Owned() {
			probes, err := c.Probes(fl.Name)
			if err != nil {
				return "", fmt.Errorf("%s's probes: %w", fl.Name, err)
			}
			if len(probes) > 0 {
				return fmt.Sprintf("%s's probe %s runs every %s", fl.Name, probes[0].Name, probes[0].Every), nil
			}
		}
		return "", nil
	}
}

// saysRested adds c.Rested's line to each owned fleet's ledger. One that
// can't be added is said, and the engine ends all the same (R9): its run in
// the machine's database says why it stopped.
func (f *Fleets) saysRested(ctx context.Context, c Config, at time.Time, grace time.Duration) {
	if c.Rested == nil {
		return
	}
	for _, fl := range f.Owned() {
		db, err := f.peek(fl.Name)
		if err == nil && db == nil {
			err = errors.New("it has no database")
		}
		var head spec.Head
		if err == nil {
			head, err = db.Head(ctx, c.Machine)
		}
		var line []byte
		if err == nil {
			line, err = c.Rested(head, c.Machine, fl.Name, at, grace)
		}
		if err == nil {
			_, err = db.Append(ctx, line)
		}
		if err != nil {
			said(c.Say)("%s's ledger does not say that the Engine stopped by itself: %v", fl.Name, err)
		}
	}
}
