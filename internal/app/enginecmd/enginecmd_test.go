package enginecmd

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// door is the Engine as a test sets it: Apply answers take, and each
// Applied call moves the clock on by its wait and answers answer.
type door struct {
	spec.EngineDoor
	take    error
	answer  func(calls int) (spec.EngineApplied, bool, error)
	clock   *time.Time
	applied int
}

func (d *door) Apply(context.Context, spec.EngineCommand) (spec.EngineQueued, error) {
	return spec.EngineQueued{ID: "c1"}, d.take
}

func (d *door) Applied(_ context.Context, _ string, wait time.Duration) (spec.EngineApplied, bool, error) {
	d.applied++
	*d.clock = d.clock.Add(wait)
	return d.answer(d.applied)
}

func notYet(int) (spec.EngineApplied, bool, error) { return spec.EngineApplied{}, false, nil }

// A Command is the command's own round again only with the Engine down. Its
// refusal and its worker's decline are untaken, never a round; at a refusal
// the command is told nothing taken; otherwise it is told Taken once. A Command sent whose answer
// failed, an Engine gone while it is waited on, and one never answered by
// the bound are not answered, never a second apply; a done one is its
// answer.
//
// What it costs when this fails: run <kind> starts two instances, one the
// worker's and one the command's own.
func TestOnlyACommandNotTakenRunsTheCommandsOwnRound(t *testing.T) {
	t.Parallel()
	gone := errors.New("skein-engine's socket: read: connection reset by peer")
	for name, tc := range map[string]struct {
		take   error
		answer func(int) (spec.EngineApplied, bool, error)
		want   Handed
		err    bool
		polls  int
	}{
		"down":    {take: spec.ErrEngineDown, want: NoWorker, err: true},
		"refused": {take: spec.ErrEngineNoWorker, want: Untaken, err: true},
		"declined": {answer: func(int) (spec.EngineApplied, bool, error) {
			return spec.EngineApplied{Declined: "another home"}, true, nil
		}, want: Untaken, err: true, polls: 1},
		"sent then error": {take: gone, want: NotAnswered, err: true},
		"gone while waited on": {answer: func(n int) (spec.EngineApplied, bool, error) {
			if n == 2 {
				return spec.EngineApplied{}, false, gone
			}
			return spec.EngineApplied{}, false, nil
		}, want: NotAnswered, err: true, polls: 2},
		"never answered": {answer: notYet, want: NotAnswered, polls: 2},
		"done": {answer: func(n int) (spec.EngineApplied, bool, error) {
			return spec.EngineApplied{Code: 5}, n == 2, nil
		}, want: Done, polls: 2},
	} {
		now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
		d := &door{take: tc.take, answer: tc.answer, clock: &now}
		let := 0
		_, got, err := Hand(t.Context(), d, spec.EngineCommand{}, func() time.Time { return now }, Bound(0), func(t Told) {
			if t == Taken {
				let++
			}
		})
		if got != tc.want || (err != nil) != tc.err || d.applied != tc.polls {
			t.Errorf("%s: %v %v after %d polls, want %v, an error %v, %d polls", name, got, err, d.applied, tc.want, tc.err, tc.polls)
		}
		if got == Untaken && !errors.Is(err, ErrUntaken) {
			t.Errorf("%s: %v does not say nothing was done", name, err)
		}
		if wantLet := map[bool]int{true: 0, false: 1}[tc.take != nil && got != NotAnswered]; let != wantLet {
			t.Errorf("%s: told Taken %d times, want %d", name, let, wantLet)
		}
	}
}

// The command waits for what was done no longer than its bound, in waits
// no longer than the Engine holds one call: the bound for a plan of one
// action is spec.EngineApplyEach, since an untaken Command is answered by
// spec.EngineCommandBound, and is said once to be applying past that; a
// plan of many waits longer, never as long as the Engine holds it.
//
// What it costs when this fails: a start with a clone ends not ready while
// the worker still applies it, a person waits past the bound they were
// told, or the Command is let go while the command still waits for it.
func TestTheCommandWaitsItsBoundAndNoLonger(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		actions int
		want    time.Duration
	}{{0, spec.EngineCommandBound}, {1, spec.EngineApplyEach}, {2, 2 * spec.EngineApplyEach}, {9, spec.EngineCommandHeld - spec.EngineCommandBound}} {
		start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
		now := start
		d := &door{answer: notYet, clock: &now}
		var told []Told
		if _, got, _ := Hand(t.Context(), d, spec.EngineCommand{}, func() time.Time { return now }, Bound(tc.actions), func(t Told) { told = append(told, t) }); got != NotAnswered || now.Sub(start) != tc.want {
			t.Errorf("%d actions: waited %s and %v, want %s and not answered", tc.actions, now.Sub(start), got, tc.want)
		}
		wantTold := []Told{Taken, Applying}
		if tc.want == spec.EngineCommandBound {
			wantTold = wantTold[:1]
		}
		if !reflect.DeepEqual(told, wantTold) {
			t.Errorf("%d actions: told %v, want %v", tc.actions, told, wantTold)
		}
		if calls := int((tc.want + spec.EngineWaitMost - 1) / spec.EngineWaitMost); d.applied != calls {
			t.Errorf("%d actions: %d calls, want %d of at most %s", tc.actions, d.applied, calls, spec.EngineWaitMost)
		}
	}
}

// A command with a wait of its own waits on its Command what is left of
// that wait and Margin, never past the bound, and Margin alone once the
// wait is over; a command with none waits the bound.
//
// What it costs when this fails: stop --wait 20s waits five minutes on an
// Engine that took the stop and is stuck.
func TestAWaitOfItsOwnCutsTheBound(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 8, 22, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		by   time.Time
		want time.Duration
	}{
		{time.Time{}, Bound(1)},
		{now.Add(20 * time.Second), 20*time.Second + Margin},
		{now.Add(-time.Minute), Margin},
		{now.Add(time.Hour), Bound(1)},
	} {
		if got := Within(Bound(1), tc.by, now); got != tc.want {
			t.Errorf("by %s: %s, want %s", tc.by.Sub(now), got, tc.want)
		}
	}
}

// What a worker did is each line its apply wrote: done, failed with why,
// and refused with its reason where a guard held it, ending on the code
// given; a value that is no run-log line is left out, and so is a blocked
// start, the plan's line the caller printed.
//
// What it costs when this fails: the person reads "done" for a start a
// guard held, or a missing login's finding once per agent it blocks.
func TestAnOutcomeIsEachLineTheApplyWrote(t *testing.T) {
	t.Parallel()
	got := Outcome([]any{
		ledger.Line{Agent: "hub", Action: ledger.Started, Reason: "declared"},
		ledger.Line{Agent: "builder-2", Action: ledger.FailedAction, Reason: "no folder"},
		ledger.Line{Agent: "builder-3", Action: ledger.Queued, Reason: "the cap"},
		ledger.Line{Agent: "builder-4", Action: ledger.Blocked, Reason: "refused: git: me/acme: no access"},
		"not a line",
		spec.EngineAction{Action: "asked hub", Outcome: spec.EngineActionDone, Reason: "asked"},
	}, 5)
	want := []spec.EngineAction{
		{Action: "started hub", Outcome: spec.EngineActionDone, Reason: "declared"},
		{Action: "failed builder-2", Outcome: spec.EngineActionFailed, Reason: "no folder"},
		{Action: "queued builder-3", Outcome: spec.EngineActionRefused, Reason: "the cap"},
		{Action: "asked hub", Outcome: spec.EngineActionDone, Reason: "asked"},
	}
	if got.Code != 5 || !slices.Equal(got.Actions, want) {
		t.Errorf("%+v", got)
	}
}

// commands is a worker's side of the Engine as a test sets it: each
// Pending answers the next of its answers, then ends the test's context.
type commands struct {
	answers []func() (spec.EngineCommand, bool, error)
	done    []spec.EngineApplied
	end     context.CancelFunc
}

func (c *commands) Pending(context.Context, string, time.Duration) (spec.EngineCommand, bool, error) {
	if len(c.answers) == 0 {
		c.end()
		return spec.EngineCommand{}, false, context.Canceled
	}
	next := c.answers[0]
	c.answers = c.answers[1:]
	return next()
}

func (c *commands) Done(_ context.Context, a spec.EngineApplied) error {
	c.done = append(c.done, a)
	return nil
}

// The worker does each Command it is given and says what it did under the
// Command's id; an ask that found none asks again, and one the Engine
// refused is said and asked again after the wait.
//
// What it costs when this fails: a Command taken and never answered, or a
// worker that stops asking after the Engine's first fault.
func TestTheWorkerAnswersEachCommandItTakes(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := &commands{end: cancel, answers: []func() (spec.EngineCommand, bool, error){
		func() (spec.EngineCommand, bool, error) { return spec.EngineCommand{}, false, nil },
		func() (spec.EngineCommand, bool, error) { return spec.EngineCommand{}, false, errors.New("refused") },
		func() (spec.EngineCommand, bool, error) {
			return spec.EngineCommand{ID: "c7", Command: "start"}, true, nil
		},
	}}
	var said []string
	Serve(ctx, c, "acme", func(_ context.Context, m spec.EngineCommand) spec.EngineApplied {
		return spec.EngineApplied{Code: 5, Replan: []string{m.Command}}
	}, time.Millisecond, func(format string, _ ...any) { said = append(said, format) })
	if len(c.done) != 1 || c.done[0].ID != "c7" || c.done[0].Code != 5 || c.done[0].Replan[0] != "start" {
		t.Errorf("answered %+v, want c7's", c.done)
	}
	if len(said) != 1 {
		t.Errorf("said %q, want the one refusal", said)
	}
}

// A worker on call takes and answers its Commands as a fleet's worker
// does, and returns of itself at the first wait that ends with none: a
// Command after that is left for the next worker, never taken.
//
// What it costs when this fails: a worker on call that never ends, which
// is a watch nobody asked for, or one that ends with a Command untaken.
func TestAWorkerOnCallEndsOnceNoCommandWaits(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := &commands{end: cancel, answers: []func() (spec.EngineCommand, bool, error){
		func() (spec.EngineCommand, bool, error) { return spec.EngineCommand{}, false, errors.New("refused") },
		func() (spec.EngineCommand, bool, error) {
			return spec.EngineCommand{ID: "c7", Command: "start"}, true, nil
		},
		func() (spec.EngineCommand, bool, error) { return spec.EngineCommand{}, false, nil },
		func() (spec.EngineCommand, bool, error) {
			return spec.EngineCommand{ID: "c8", Command: "park"}, true, nil
		},
	}}
	Answer(ctx, c, "tidy", func(_ context.Context, m spec.EngineCommand) spec.EngineApplied {
		return spec.EngineApplied{Replan: []string{m.Command}}
	}, time.Millisecond, func(string, ...any) {})
	if len(c.done) != 1 || c.done[0].ID != "c7" {
		t.Errorf("answered %+v, want c7's alone", c.done)
	}
	if len(c.answers) != 1 || ctx.Err() != nil {
		t.Errorf("%d of its asks left, the test's end %v: want it to return of itself before c8", len(c.answers), ctx.Err())
	}
}

// endsInHand is a worker's Commands that hand it one Command, then end
// the worker's context as the Engine's stop does, with that Command in
// hand, and note the context its answer was told back on.
type endsInHand struct {
	commands
	doneCtx error
}

func (c *endsInHand) Done(ctx context.Context, a spec.EngineApplied) error {
	c.doneCtx = ctx.Err()
	return c.commands.Done(ctx, a)
}

// A worker told to end while it does a Command finishes it and tells its
// answer back, neither on the ended context, and then asks for no other.
//
// What it costs when this fails: an Engine stop, a down or an up with a new
// environment ends a fleet's worker mid-Command, and the command that handed
// it waits its whole bound, five minutes, for an answer nobody sends, with
// the Command maybe applied.
func TestACommandInHandIsAnsweredPastTheWorkersEnd(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := &endsInHand{commands: commands{end: cancel, answers: []func() (spec.EngineCommand, bool, error){
		func() (spec.EngineCommand, bool, error) {
			return spec.EngineCommand{ID: "c7", Command: "stop"}, true, nil
		},
		func() (spec.EngineCommand, bool, error) {
			return spec.EngineCommand{ID: "c8", Command: "park"}, true, nil
		},
	}}}
	var doCtx error
	Serve(ctx, c, "acme", func(inHand context.Context, _ spec.EngineCommand) spec.EngineApplied {
		cancel() // the Engine ends the worker now
		doCtx = inHand.Err()
		return spec.EngineApplied{Code: 0}
	}, time.Millisecond, func(string, ...any) {})
	if doCtx != nil || c.doneCtx != nil {
		t.Errorf("the Command in hand was done on %v and answered on %v, want neither ended", doCtx, c.doneCtx)
	}
	if len(c.done) != 1 || c.done[0].ID != "c7" {
		t.Errorf("answered %+v, want c7's alone", c.done)
	}
	if len(c.answers) != 1 {
		t.Errorf("%d of its asks left, want c8 never asked for once the worker was ended", len(c.answers))
	}
}
