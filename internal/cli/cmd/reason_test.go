package cmd

import (
	"errors"
	"fmt"
	"testing"

	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// The token an apply's ending names reaches the caller's terminal through
// the Engine's worker, as its closing words' third line; words from a
// worker that sent none name none.
//
// What it costs when this fails: a start the worker applied that queued or
// failed ends without its cause, where the command's own apply names it.
func TestTheWorkersClosingWordsCarryTheirToken(t *testing.T) { //nolint:paralleltest // serial: capture swaps os.Stdout, and ui.Ended is the run's
	was := ui.Ended
	t.Cleanup(func() { ui.Ended = was })
	for _, c := range []struct {
		reason string
		want   reasons.Token
	}{
		{"started 0, 1 queued\nskein up --apply --watch\nqueued", reasons.CauseQueued},
		{"1 of 1 actions failed; each is in the ledger\n\nstart_failed", reasons.CauseStartFailed},
		{"started 0, 1 queued\nskein up --apply --watch", ""},
	} {
		ui.Ended = nil
		words := spec.EngineAction{Action: closingMark + "stopped at", Outcome: spec.EngineActionDone, Reason: c.reason}
		capture(t, func() int { return applied(spec.EngineApplied{Actions: []spec.EngineAction{words}}) })
		if ui.Ended == nil || ui.Ended.Reason() != c.want {
			t.Errorf("words %q ended on %+v, want the token %q", c.reason, ui.Ended, c.want)
		}
	}
}

// A run that queued starts names the queue as its cause, so its last line
// says so though it exits 0 (design frame 8.3).
//
// What it costs when this fails: a script cannot tell a start that queued
// from one that started without reading --json.
func TestAQueuedStartNamesTheQueue(t *testing.T) {
	t.Parallel()
	if got := heldEnding(2, 1).Reason(); got != reasons.CauseQueued {
		t.Errorf("a queue names %q, want %q", got, reasons.CauseQueued)
	}
}

// What a hand-off read of the Engine is the run's cause: down, or of
// another release, wrapped as the door wraps them; anything else, a Command
// taken and not answered among it, names none.
//
// What it costs when this fails: a run the Engine being down failed says
// only "refused", or a Command that may yet apply is called safe to run
// again.
func TestAnEnginesErrorIsTheRunsCause(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err  error
		want reasons.Token
	}{
		{fmt.Errorf("dial: %w", spec.ErrEngineDown), reasons.CauseEngineDown},
		{fmt.Errorf("%w: engine 3, skein 4", spec.ErrDoorMismatch), reasons.CauseDoorMismatch},
		{fmt.Errorf("asking the Engine: %w", spec.ErrEngineSlow), reasons.CauseEngineSlow},
		{errors.New("the answer was cut off"), ""},
		{nil, ""},
	} {
		if got := engineCause(c.err); got != c.want {
			t.Errorf("engineCause(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}
