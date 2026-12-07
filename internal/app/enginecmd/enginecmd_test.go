package enginecmd

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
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

// A Command is the command's own round again only where nothing can have
// been taken: the Engine down, or its refusal, and there the command keeps
// its round lock; otherwise it lets the lock go once. A Command sent whose answer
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
		"down":            {take: spec.ErrEngineDown, want: NoWorker},
		"refused":         {take: spec.ErrEngineNoWorker, want: NoWorker},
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
		_, got, err := Hand(t.Context(), d, spec.EngineCommand{}, func() time.Time { return now }, spec.EngineCommandBound, func() { let++ })
		if got != tc.want || (err != nil) != tc.err || d.applied != tc.polls {
			t.Errorf("%s: %v %v after %d polls, want %v, an error %v, %d polls", name, got, err, d.applied, tc.want, tc.err, tc.polls)
		}
		if wantLet := map[bool]int{true: 0, false: 1}[got == NoWorker]; let != wantLet {
			t.Errorf("%s: the round lock was let go %d times, want %d", name, let, wantLet)
		}
	}
}

// The command waits for what was done no longer than its bound, in waits
// no longer than the Engine holds one call: a done answer within it is
// what the command ends on.
//
// What it costs when this fails: a person waits past the bound they were
// told, or a call the Engine cuts short reads as not answered.
func TestTheCommandWaitsItsBoundAndNoLonger(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	now := start
	d := &door{answer: notYet, clock: &now}
	if _, got, _ := Hand(t.Context(), d, spec.EngineCommand{}, func() time.Time { return now }, spec.EngineCommandBound, func() {}); got != NotAnswered || now.Sub(start) != spec.EngineCommandBound {
		t.Errorf("waited %s and %v, want %s and not answered", now.Sub(start), got, spec.EngineCommandBound)
	}
	if d.applied != 2 {
		t.Errorf("%d calls, want 2: 50 s then 10 s", d.applied)
	}
}

// A plan's digest is its actions, agent and what each does, in order: a
// reason that moved leaves it, another action or another order changes it.
//
// What it costs when this fails: the worker applies a plan the person was
// not shown, or refuses one only because a queue place moved.
func TestADigestIsTheActionsNotTheirReasons(t *testing.T) {
	t.Parallel()
	p := plan.Plan{Actions: []plan.Action{{Agent: "hub", Do: plan.Start, Reason: "queued 3rd"}, {Agent: "builder-2", Do: plan.Park}}}
	moved := plan.Plan{Actions: []plan.Action{{Agent: "hub", Do: plan.Start, Reason: "queued 1st"}, {Agent: "builder-2", Do: plan.Park}}}
	other := plan.Plan{Actions: []plan.Action{{Agent: "hub", Do: plan.Queued}, {Agent: "builder-2", Do: plan.Park}}}
	turned := plan.Plan{Actions: []plan.Action{{Agent: "builder-2", Do: plan.Park}, {Agent: "hub", Do: plan.Start}}}
	if Digest(p) != Digest(moved) {
		t.Error("a moved reason changed the digest")
	}
	if Digest(p) == Digest(other) || Digest(p) == Digest(turned) {
		t.Error("another action or order kept the digest")
	}
}

// What a worker did is each line its apply wrote: done, failed with why,
// and refused with its reason where a guard held it, ending on the code
// given; a value that is no run-log line is left out.
//
// What it costs when this fails: the person reads "done" for a start a
// guard held.
func TestAnOutcomeIsEachLineTheApplyWrote(t *testing.T) {
	t.Parallel()
	got := Outcome([]any{
		ledger.Line{Agent: "hub", Action: ledger.Started, Reason: "declared"},
		ledger.Line{Agent: "builder-2", Action: ledger.FailedAction, Reason: "no folder"},
		ledger.Line{Agent: "builder-3", Action: ledger.Queued, Reason: "the cap"},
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
