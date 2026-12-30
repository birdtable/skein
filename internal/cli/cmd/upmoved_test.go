package cmd

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// beforeUp has move run each time the worker takes a fleet start door is
// handed, before it plans, with how many it has taken.
func beforeUp(door *fakeDoor, move func(n int)) {
	do, seen := door.applied, []string{}
	door.applied = func(c spec.EngineCommand) (spec.EngineApplied, bool) {
		if c.Command == names.VerbUp && !slices.Contains(seen, c.ID) {
			seen = append(seen, c.ID)
			move(len(seen))
		}
		return do(c)
	}
}

// ups is how many fleet starts door was handed.
func ups(door *fakeDoor) (n int) {
	for _, c := range door.sent {
		if c.Command == names.VerbUp {
			n++
		}
	}
	return n
}

// A fleet start that the fleet moved under is planned once more, from what
// runs now and not from the world a round kept, and that plan is applied: the
// round of a fleet the Engine owns starts the agents that wait while a person
// types the same start again.
//
// What it costs when this fails: a person who types skein fleet start twice
// is told to run it again, with nothing wrong.
func TestAFleetStartPlansOnceMoreWhenTheFleetMoved(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := enginedOver(t, fmt.Sprintf(twoAgents, 2), nil)
	p.worktree(t, "hub")
	t.Cleanup(derived.Register())
	keptRound(t, p, new(atomic.Bool)) // the world of a round before it, with nobody up
	beforeUp(door, func(n int) {
		if n == 1 { // the Engine's own round started hub, which the ledger does not say yet
			p.fake.Hold("acme", "hub")
			p.session(t, map[string]string{"hub": "idle"})
		}
	})
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if started := p.starts(); code != 0 || ups(door) != 2 || len(started) != 1 || !strings.Contains(started[0], "builder") {
		t.Errorf("exit %d, %d fleet starts handed on, started %v, want builder alone by the second\n%s", code, ups(door), started, out)
	}
	says(t, "fleet start", out, "the fleet moved since this plan, so nothing of it was applied; planned once more:")
}

// Where the round the fleet moved under started everyone the start meant to,
// the start says who and ends well.
//
// What it costs when this fails: a person who types skein fleet start as the
// Engine's round starts the same agents reads that nothing was started.
func TestAFleetStartSaysWhoWasStartedWhileItWasPlanned(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := enginedOver(t, fmt.Sprintf(twoAgents, 2), nil)
	p.worktree(t, "hub")
	t.Cleanup(derived.Register())
	keptRound(t, p, new(atomic.Bool))
	beforeUp(door, func(n int) {
		if n == 1 {
			p.fake.Hold("acme", "hub")
			p.fake.Hold("acme", "builder")
			p.session(t, map[string]string{"hub": "idle", "builder": "idle"})
		}
	})
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if started := p.starts(); code != 0 || len(started) != 0 {
		t.Errorf("exit %d, started %v, want done and none\n%s", code, started, out)
	}
	says(t, "fleet start", out, "hub was started while this was planned; the roster runs")
}

// A fleet that moves under the second plan too is refused as any other
// command's is, with nothing started, and never planned a third time.
//
// What it costs when this fails: a fleet start goes round for as long as the
// fleet moves, or ends as done with nothing started.
func TestAFleetStartIsPlannedNoThirdTime(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor and con.DryRun()
	p, door := engined(t, nil)
	holds := holdsOf(envDirs(t), "acme")
	beforeUp(door, func(n int) { // stopped under the first plan, let go under the second
		var err error
		if n == 1 {
			err = holds.HoldStopped(t.Context(), []string{"builder"}, "operator", time.Now())
		} else {
			_, err = holds.ReleaseStopped(t.Context(), nil)
		}
		if err != nil {
			t.Error(err)
		}
	})
	out, code := capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if code != ending.Code(ending.NotReady) || ups(door) != 2 || len(p.starts()) != 0 {
		t.Errorf("exit %d, %d fleet starts handed on, started %v, want not ready, 2 and none\n%s", code, ups(door), p.starts(), out)
	}
	if e := ui.Ended.Load(); e == nil || e.Reason() != reasons.CauseFleetMoved {
		t.Errorf("it ended on %+v, want %s", e, reasons.CauseFleetMoved)
	}
	says(t, "fleet start", out, "run it again")
}
