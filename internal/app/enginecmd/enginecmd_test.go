package enginecmd

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"sync/atomic"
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

// What a worker did is each line its apply wrote, with the agent it is of:
// done, failed with why,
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
		{Action: "started hub", Agent: "hub", Outcome: spec.EngineActionDone, Reason: "declared"},
		{Action: "failed builder-2", Agent: "builder-2", Outcome: spec.EngineActionFailed, Reason: "no folder"},
		{Action: "queued builder-3", Agent: "builder-3", Outcome: spec.EngineActionRefused, Reason: "the cap"},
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
	took    []bool // what each ask said of its fleet being kept
}

func (c *commands) Pending(_ context.Context, _ string, kept bool, _ time.Duration) (spec.EngineCommand, bool, error) {
	c.took = append(c.took, kept)
	if len(c.answers) == 0 {
		c.end()
		return spec.EngineCommand{}, false, context.Canceled
	}
	next := c.answers[0]
	c.answers = c.answers[1:]
	return next()
}

func (c *commands) Landed(context.Context, string, []spec.EngineAction) error { return nil }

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
	Serve(ctx, c, "acme", Does{Do: func(_ context.Context, m spec.EngineCommand) spec.EngineApplied {
		return spec.EngineApplied{Code: 5, Replan: []string{m.Command}}
	}}, time.Millisecond, func(format string, _ ...any) { said = append(said, format) })
	if len(c.done) != 1 || c.done[0].ID != "c7" || c.done[0].Code != 5 || c.done[0].Replan[0] != "start" {
		t.Errorf("answered %+v, want c7's", c.done)
	}
	if len(said) != 1 {
		t.Errorf("said %q, want the one refusal", said)
	}
}

// says is an answer of the Engine's: its word on whether the fleet is kept.
func says(word string) func() (spec.EngineCommand, bool, error) {
	return func() (spec.EngineCommand, bool, error) { return spec.EngineCommand{Command: word}, true, nil }
}

// takes is an answer of the Engine's: the Command id.
func takes(id string) func() (spec.EngineCommand, bool, error) {
	return func() (spec.EngineCommand, bool, error) {
		return spec.EngineCommand{ID: id, Command: "start"}, true, nil
	}
}

// One worker answers its fleet's Commands whether or not the fleet is kept,
// and makes rounds only while it is: none before the Engine says kept,
// beside its Commands from then, ended before the next Command once the
// Engine says not kept, and made again when it is kept again. The Engine's
// word is no Command, so it is not answered, and each ask says what the
// worker last heard.
//
// What it costs when this fails: a fleet that only ever had a start has
// rounds nobody asked for (R1), a fleet handed over has none, or down
// leaves a round running.
func TestTheOneWorkerMakesRoundsOnlyWhileItsFleetIsKept(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := &commands{end: cancel, answers: []func() (spec.EngineCommand, bool, error){
		takes("c1"), says(spec.EngineSaysKept), takes("c2"), says(spec.EngineSaysNotKept), takes("c3"), says(spec.EngineSaysKept), takes("c4"),
	}}
	var running atomic.Int32
	began := make(chan struct{}, 2)
	during := map[string]int32{}
	code := Work(ctx, func(asking context.Context, keeps func(bool)) {
		Serve(asking, c, "acme", Does{Do: func(_ context.Context, m spec.EngineCommand) spec.EngineApplied {
			if m.ID == "c2" || m.ID == "c4" {
				<-began
			}
			during[m.ID] = running.Load()
			return spec.EngineApplied{}
		}, Keeps: keeps}, time.Millisecond, func(string, ...any) {})
	}, func(rounds context.Context) int {
		running.Add(1)
		defer running.Add(-1)
		began <- struct{}{}
		<-rounds.Done()
		return 7
	})
	if want := map[string]int32{"c1": 0, "c2": 1, "c3": 0, "c4": 1}; !maps.Equal(during, want) {
		t.Errorf("the rounds running at each Command: %v, want %v", during, want)
	}
	if len(c.done) != 4 || code != 7 || running.Load() != 0 {
		t.Errorf("%d answers, ended %d with %d rounds running, want the four Commands', the rounds' 7 and none", len(c.done), code, running.Load())
	}
	if want := []bool{false, false, true, true, false, false, true, true}; !slices.Equal(c.took, want) {
		t.Errorf("the asks said kept %v, want %v", c.took, want)
	}
}
