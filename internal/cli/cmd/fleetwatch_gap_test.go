package cmd

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/orchestrator/loop"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// longGap is a gap no test here waits out: eventRoundAfter gives a round 20 s.
const longGap = 2 * time.Minute

// A message kept for an agent is acted on at once by the fleet's worker,
// however long its rounds wait.
//
// What it costs when this fails: an agent that is down starts half a minute
// after the message that wakes it, in a fleet whose rounds are slow.
func TestAKeptMessageIsActedOnAtOnce(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	why, _, _ := eventRoundAfter(t, tenRunning(t), longGap, func(moves chan<- spec.Moved) {
		moves <- spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "a3", What: spec.LedgerSent}
	})
	if want := "changed: a3 sent"; why != want {
		t.Errorf("the round ran for %q, want %q", why, want)
	}
}

// The end of a turn of an agent asked to stand down is acted on at once by
// the fleet's worker, however long its rounds wait.
//
// What it costs when this fails: an agent that has stood down keeps its place
// and its memory for half a minute more, in a fleet whose rounds are slow.
func TestTheEndOfAStandDownIsActedOnAtOnce(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := tenRunning(t)
	why, _, _ := eventRoundAfter(t, p, longGap, func(moves chan<- spec.Moved) {
		if err := holdsOf(envDirs(t), "acme").HoldAsleep(t.Context(), "a3", time.Now()); err != nil {
			t.Error(err)
		}
		moves <- spec.Moved{Project: "acme", Table: spec.MovedEvents, Agent: "a3", What: spec.SpoolTurnEnd}
	})
	if want := "changed: the session of a3, turn.end"; why != want {
		t.Errorf("the round ran for %q, want %q", why, want)
	}
}

// A person's command is applied between two rounds at once, however long the
// rounds wait: it takes the fleet's turn, which a worker that waits does not
// hold.
//
// What it costs when this fails: skein agent stop, or a start, answers half a
// minute later in a fleet whose rounds are slow.
func TestACommandIsAppliedWhileTheRoundsWait(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout
	p := tenRunning(t)
	holds := holdsOf(envDirs(t), "acme")
	why, _, _ := eventRoundAfter(t, p, longGap, func(moves chan<- spec.Moved) {
		if err := holds.HoldStopped(t.Context(), []string{"a5"}, "stop", time.Now()); err != nil {
			t.Error(err)
		}
		ctx, cancel := context.WithTimeout(loopCtx(context.Background(), p.file), 15*time.Second)
		defer cancel()
		release, free := loop.Turn(ctx, "acme")
		release()
		got := doCommand(ctx, p.file, spec.EngineCommand{Fleet: "acme", Command: lifeLift, File: p.file, Args: map[string]string{argAgents: "a5"}})
		held, err := holds.ReadStopped()
		if _, still := held["a5"]; !free || got.Code != 0 || err != nil || still {
			t.Errorf("a command in the rounds' wait: turn free %v, %+v, a5 still held %v, %v", free, got, still, err)
		}
		moves <- spec.Moved{Project: "acme", Table: spec.MovedLedger, Agent: "a3", What: spec.LedgerSent}
	})
	if want := "changed: a3 sent"; why != want { // the test's own end of the wait
		t.Errorf("the command waited for a round, run for %q", why)
	}
}

// Which events end the wait between rounds: those somebody waits on.
//
// What it costs when this fails: every turn that ends in a big fleet runs a
// round of its own again, or an agent paused for its notes stays down.
func TestWhatEndsTheWaitBetweenRounds(t *testing.T) { //nolint:paralleltest // serial: newProject sets the process's environment
	p := newProject(t, tenAgents())
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	holds, now := holdsOf(fl.Dirs, "acme"), time.Now()
	for _, err := range []error{
		holds.HoldAsleep(t.Context(), "a1", now),
		holds.HoldStopped(t.Context(), []string{"a2"}, "stop", now),
		holds.HoldNotAsked(t.Context(), []string{"a3"}, "hub", now),
		holds.HoldParked(t.Context(), "a4", plan.BySkein, "", now),
		holds.HoldParked(t.Context(), "a5", plan.BySkein, "made room: hub", now),
		holds.HoldParked(t.Context(), "a6", "hub", "", now),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		agent, what string
		want        bool
	}{
		{"a0", spec.LedgerSent, true},
		{"a0", spec.ClockUntaken, true}, // a note its hook did not take
		{"a0", spec.SpoolTurnEnd, false},
		{"a0", spec.SpoolAttention, false},
		{"a0", spec.LedgerStarted, false},
		{"a1", spec.SpoolTurnEnd, true},
		{"a1", spec.SpoolTurnError, true},
		{"a1", spec.SpoolAttention, false},
		{"a2", spec.SpoolTurnEnd, true},
		{"a3", spec.SpoolTurnEnd, false}, // left off by another agent's start, and running
		{"a4", spec.LedgerParked, true},  // for the notes its hook did not take
		{"a5", spec.LedgerParked, false}, // for another's start
		{"a6", spec.LedgerParked, false}, // by its lead
	} {
		if got := fl.atOnce(t.Context(), plan.Event{Agent: c.agent, What: c.what}); got != c.want {
			t.Errorf("%s of %s ends the wait: %v, want %v", c.what, c.agent, got, c.want)
		}
	}
}
