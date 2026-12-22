package hook

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/hookask"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An ask the small hook program handed on decides as the same error from a
// live Engine does: the same exit status, the same words and the same
// records, answered alone where the plain entry answers alone, and the
// Engine is not asked again.
//
// What it costs when this fails: a tool call the Engine did not answer is
// let through where skein's own hook would refuse it (R9), or refused where
// it would answer alone, depending only on which program the plugin ran.
func TestAHandedAskDecidesAsALiveOneDoes(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv, and it moves restartWait
	w := restartWait
	t.Cleanup(func() { restartWait = w })
	restartWait = 0 // a restarting or down Engine is not waited for: the test is of what is decided after
	errs := map[string]error{
		"restarting": fmt.Errorf("%w (its lock is held by process 7)", spec.ErrEngineRestarting),
		"down":       spec.ErrEngineDown,
		"not set up": spec.ErrFleetNotSetUp,
		"slow":       fmt.Errorf("%w (its lock is held by process 7): %w", spec.ErrEngineSlow, context.DeadlineExceeded),
		"deadline":   context.DeadlineExceeded,
		"door":       fmt.Errorf("%w: door 37 asked door 38", spec.ErrDoorMismatch),
		"not asked":  spec.ErrEngineNotAsked,
		"failed":     errors.New("connection reset by peer"),
	}
	entries := []struct{ event, guard, payload string }{
		{EvPreToolUse, "", bash("ls")},
		{EvPreToolUse, GuardGate, bash("git push")},
		{EvStop, "", `{"session_id":"s1"}`},
	}
	for name, err := range errs {
		for _, e := range entries {
			live := newFixture(t, "builder-2", "building")
			live.d.Engine = &asked{err: err}
			liveCode := live.run(e.event, e.guard, e.payload)

			handed := newFixture(t, "builder-2", "building")
			engine := &asked{answer: spec.HookAnswer{Stdout: []byte("asked again")}}
			handed.d.Engine = engine
			handed.d.Handed = hookask.Hand("q1", hookask.Asked{Err: err, Began: time.Now()}, time.Now().Add(time.Minute))
			handedCode := handed.run(e.event, e.guard, e.payload)

			what := name + ", " + e.event + " " + e.guard
			if len(engine.asks) != 0 {
				t.Errorf("%s: the Engine was asked again: %+v", what, engine.asks)
			}
			if handedCode != liveCode || handed.out.String() != live.out.String() || handed.err.String() != live.err.String() {
				t.Errorf("%s: handed %d, %q, %q; live %d, %q, %q", what, handedCode, handed.out.String(), handed.err.String(),
					liveCode, live.out.String(), live.err.String())
			}
			if !slices.Equal(handed.kinds(), live.kinds()) {
				t.Errorf("%s: handed recorded %v, live %v", what, handed.kinds(), live.kinds())
			}
		}
	}
}

// A payload the small hook program could not read is refused as skein's
// own hook refuses one, for a tool call, and passes for any other event.
//
// What it costs when this fails: a tool call nobody could read runs.
func TestAHandedUnreadPayloadRefusesAToolCall(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	unread := &hookask.Handed{Cause: hookask.CauseUnread, Text: "read |0: broken pipe", By: time.Now().Add(time.Minute)}
	x := newFixture(t, "builder-2", "building")
	x.d.Handed = unread
	if code := x.run(EvPreToolUse, "", ""); (code != 2 && !strings.Contains(x.out.String(), `"deny"`)) || !strings.Contains(x.out.String()+x.err.String(), "couldn't read this tool call") {
		t.Errorf("a tool call: %d, %q, %q, want it refused as unread", code, x.out.String(), x.err.String())
	}
	y := newFixture(t, "builder-2", "building")
	y.d.Handed = unread
	if code := y.run(EvStop, "", ""); code != 0 || y.out.Len()+y.err.Len() != 0 {
		t.Errorf("a stop: %d, %q, %q, want it to pass in silence", code, y.out.String(), y.err.String())
	}
}

// A handed ask is answered by the small program's deadline, which the
// runtime's timeout started, not by a budget counted again from skein's
// own start; a later one, or none, leaves the entry's own.
//
// What it costs when this fails: skein's hook answers after the runtime
// gave up on the entry, and a closed guard's refusal is lost.
func TestAHandedAskKeepsTheSmallProgramsDeadline(t *testing.T) {
	t.Parallel()
	now := time.Unix(1700000000, 0)
	own := now.Add(time.Duration(budgetOf(EvPreToolUse, GuardGate))*time.Second - margin)
	earlier := now.Add(3 * time.Second)
	if got := deadlineOf(EvPreToolUse, GuardGate, &hookask.Handed{Cause: hookask.CauseSlow, By: earlier}, now); !got.Equal(earlier) {
		t.Errorf("handed with an earlier deadline: %s, want %s", got, earlier)
	}
	if got := deadlineOf(EvPreToolUse, GuardGate, &hookask.Handed{Cause: hookask.CauseSlow, By: own.Add(time.Hour)}, now); !got.Equal(own) {
		t.Errorf("handed with a later deadline: %s, want the entry's own %s", got, own)
	}
	if got := deadlineOf(EvPreToolUse, GuardGate, nil, now); !got.Equal(own) {
		t.Errorf("nothing handed: %s, want %s", got, own)
	}
}

// never is a payload that never comes.
type never struct{}

func (never) Read([]byte) (int, error) { select {} }

// A plain tool call handed on with a cause that refuses it is refused at the
// deadline too, however slow skein was to start and record: the answer was
// known when it was handed. One whose cause leaves the call to skein's own
// guards passes there, as it does with an Engine it asked itself.
//
// What it costs when this fails: with the Engine down, a tool call goes
// through on a busy machine because skein took too long to say no (R9).
func TestAHandedRefusalIsKeptAtTheDeadline(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for cause, refuses := range map[string]bool{
		hookask.CauseDown: true, hookask.CauseRestarting: true, hookask.CauseNotSetUp: true, hookask.CauseUnread: true,
		hookask.CauseSlow: false, hookask.CauseDeadline: false, hookask.CauseDoor: false, hookask.CauseFailed: false,
	} {
		x := newFixture(t, "builder-2", "building")
		x.d.In = io.Reader(never{})
		x.d.Handed = &hookask.Handed{ID: "q1", Cause: cause, By: time.Now().Add(20 * time.Millisecond)}
		code := Run("claude", EvPreToolUse, "", x.d)
		if said := x.out.String() + x.err.String(); (code == 2 || strings.Contains(said, `"deny"`)) != refuses {
			t.Errorf("%s: exit %d, %q; want it refused: %v", cause, code, said, refuses)
		}
	}
}
