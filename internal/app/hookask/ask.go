// Package hookask is a hook's question to skein-engine, the part the small
// hook program (cmd/skein-hook) and skein's own hook (internal/hook) share:
// who the session is, the entries and their budgets, the ask with its wait
// through an Engine's restart, and the hand-off of an ask the Engine did not
// answer to skein's own hook, which decides what that means (R9), and the
// wait at a stop. It reads no file and starts no process: the Engine, the
// files' stamps and the streams come in.
package hookask

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Waits are how long an ask waits, each a field so internal/hook's tests
// can move them: Plain is how long the plain PreToolUse entry waits for one
// answer before it answers alone, the record entry's 2 s less its margin
// and the reserve to answer alone; Before is how long before the entry's
// own deadline an ask is given up, so that the hook says why once, itself,
// and Reserve what the plain entry keeps of its deadline to answer alone;
// Restart is how long from the call's start a tool call asks again for an
// Engine that is restarting before it is refused, Poll how often it asks again
// meanwhile, and DownAgain how long after a first down it asks once more,
// so the moment between one Engine's let-go of its lock and the next one's
// take is not read as stopped.
type Waits struct {
	Plain, Before, Reserve, Restart, Poll, DownAgain time.Duration
}

// Default is the Waits both hook programs run with.
func Default() Waits {
	return Waits{Plain: time.Second, Before: 100 * time.Millisecond, Reserve: 500 * time.Millisecond,
		Restart: 10 * time.Second, Poll: 250 * time.Millisecond, DownAgain: 500 * time.Millisecond}
}

// Question is one entry's question: the hook line's words, the runtime's
// payload, who asks, its id and when the hook started, and whether the
// entry answers alone when the Engine is up but slow (the plain PreToolUse
// entry: internal/hook's alone).
type Question struct {
	Runtime, Event, Guard string
	Payload               []byte
	Env                   Env
	ID                    string
	Started               time.Time
	Alone                 bool
}

// Asked is what Ask came back with: the Engine's answer, or the error the
// last ask ended on, and when the asking began.
type Asked struct {
	Answer spec.HookAnswer
	Err    error
	Began  time.Time
}

// Ask puts q to engine within ctx's deadline less what the entry keeps for
// itself (w.Before, or w.Reserve where q.Alone), and a tool call's entry
// asks again through a restart up to w.Restart from its start
// (throughARestart).
func Ask(ctx context.Context, engine spec.EngineHook, q Question, w Waits) Asked {
	began := time.Now()
	var by, end time.Time
	if dl, ok := ctx.Deadline(); ok {
		keep := w.Before
		if q.Alone {
			keep = w.Reserve
		}
		end = dl.Add(-keep)
		by = AskBy(q.Event, q.Guard, began, end, w)
	}
	ask := spec.HookAsk{
		Contract: spec.DoorVersion, ID: q.ID, Runtime: q.Runtime, Event: q.Event, Guard: q.Guard,
		Payload: bytes.Clone(q.Payload), Started: q.Started, By: by, Caller: q.Env.Caller(),
	}
	a, err := askOnce(ctx, engine, ask)
	first := Asked{Answer: a, Err: err, Began: began}
	if q.Event == EvPreToolUse {
		return throughARestart(ctx, engine, ask, first, end, w)
	}
	return first
}

// AskBy is when the first ask of the entry for event and guard gives up,
// for a call that began at began and must end by end: the plain PreToolUse
// entry keeps the record entry's window, so a slow Engine is answered alone
// as soon as before though the entry's budget holds a restart's wait; any
// other entry asks until end. Zero where end is.
func AskBy(event, guard string, began, end time.Time, w Waits) time.Time {
	if end.IsZero() || event != EvPreToolUse || guard != "" {
		return end
	}
	return Earliest(end, began.Add(w.Plain))
}

// askOnce is ask put to engine once, given up at ask.By where it is set.
func askOnce(ctx context.Context, engine spec.EngineHook, ask spec.HookAsk) (spec.HookAnswer, error) {
	if !ask.By.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, ask.By)
		defer cancel()
	}
	return engine.AskHook(ctx, ask)
}

// throughARestart is first, the first ask's, or the answer of an Engine
// that came back by until: one that is restarting is asked again every
// w.Poll, and one that is down is asked once more after w.DownAgain, at the
// first down and at the first after each restarting, since an install's
// swap leaves a moment when no Engine holds the lock. until bounds only the
// asking again: each ask gives up by its own window from the moment it is
// put, inside end, the entry's own, so the wait takes nothing from the time
// an Engine that came back has to answer. What it returns once until is
// past is the last ask's: still restarting, down, or the answer.
func throughARestart(ctx context.Context, engine spec.EngineHook, ask spec.HookAsk, first Asked, end time.Time, w Waits) Asked {
	until := Earliest(end, first.Began.Add(w.Restart))
	a, err := first.Answer, first.Err
	again := true
	for errors.Is(err, spec.ErrEngineDown) {
		pause := w.Poll
		if errors.Is(err, spec.ErrEngineRestarting) {
			again = true
		} else {
			if !again {
				break
			}
			again, pause = false, w.DownAgain
		}
		if until.IsZero() || !time.Now().Add(pause).Before(until) {
			break
		}
		select {
		case <-ctx.Done():
			return Asked{Answer: a, Err: err, Began: first.Began}
		case <-time.After(pause):
		}
		ask.By = AskBy(ask.Event, ask.Guard, time.Now(), end, w)
		a, err = askOnce(ctx, engine, ask)
	}
	return Asked{Answer: a, Err: err, Began: first.Began}
}

// Earliest is the earlier of a and b, the one that is not zero where one is.
func Earliest(a, b time.Time) time.Time {
	if a.IsZero() || (!b.IsZero() && b.Before(a)) {
		return b
	}
	return a
}
